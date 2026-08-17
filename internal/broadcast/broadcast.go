// Package broadcast implements the FIFO broadcast core: one message is fanned
// out concurrently to every target of an immutable per-batch snapshot, and
// batches are processed in order. Agent switches are serialized through the
// same coordinator so no message ever mixes old and new target sets.
package broadcast

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

// ErrClosed is returned when submitting after shutdown.
var ErrClosed = errors.New("broadcast: closed")

// ErrUpdatingAgents is returned when submitting while an agent membership
// mutation is in progress.
var ErrUpdatingAgents = errors.New("broadcast: agents updating")

// ErrDrainTimeout is returned when a switch cannot drain accepted batches in
// time; the target set is left unchanged.
var ErrDrainTimeout = errors.New("broadcast: drain timed out")

const defaultPromptTimeout = 30 * time.Second

// Target identifies one active broadcast destination. AgentID is the stable
// definition identity; RuntimeName is the current Herdr agent name to prompt.
type Target struct {
	AgentID     string
	RuntimeName string
}

// Broadcaster fans out messages to the current target set in FIFO order.
type Broadcaster struct {
	client        herdr.Client
	promptTimeout time.Duration

	queue   chan queueItem
	results chan domain.BroadcastResult
	stop    chan struct{}
	done    chan struct{}

	mu        sync.Mutex
	seq       uint64
	closed    bool
	switching bool
	targets   []Target
	accepted  uint64
	completed uint64
	batchDone chan struct{}
}

type queueItem struct {
	seq     uint64
	text    string
	targets []Target
}

// New creates a broadcaster and starts its worker. Targets start empty; the
// app installs them with SetTargets before accepting submissions.
func New(client herdr.Client, promptTimeout time.Duration) *Broadcaster {
	if promptTimeout <= 0 {
		promptTimeout = defaultPromptTimeout
	}
	b := &Broadcaster{
		client:        client,
		promptTimeout: promptTimeout,
		queue:         make(chan queueItem),
		results:       make(chan domain.BroadcastResult, 64),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
		batchDone:     make(chan struct{}),
	}
	go b.worker()
	return b
}

// SetTargets atomically installs the active target set. The app calls this
// before ready and inside the switch barrier.
func (b *Broadcaster) SetTargets(targets []Target) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.targets = append([]Target(nil), targets...)
}

// Targets returns a copy of the current active target set.
func (b *Broadcaster) Targets() []Target {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Target(nil), b.targets...)
}

// BeginMutation stops accepting new broadcasts and blocks until every
// accepted batch has completed (or drainTimeout elapses). It returns
// ErrUpdatingAgents if a mutation is already in progress and
// ErrClosed/ErrDrainTimeout accordingly.
func (b *Broadcaster) BeginMutation(drainTimeout time.Duration) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return ErrClosed
	}
	if b.switching {
		b.mu.Unlock()
		return ErrUpdatingAgents
	}
	b.switching = true
	b.mu.Unlock()

	if err := b.waitDrain(drainTimeout); err != nil {
		b.mu.Lock()
		b.switching = false
		b.mu.Unlock()
		return err
	}
	return nil
}

// EndMutation commits a new target set and resumes accepting broadcasts. A
// nil targets slice aborts the mutation and keeps the previous set.
func (b *Broadcaster) EndMutation(targets []Target) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if targets != nil {
		b.targets = append([]Target(nil), targets...)
	}
	b.switching = false
}

// waitDrain waits until completed == accepted, signalling on each completed
// batch. It is interrupted by shutdown.
func (b *Broadcaster) waitDrain(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		b.mu.Lock()
		if b.completed == b.accepted {
			b.mu.Unlock()
			return nil
		}
		ch := b.batchDone
		stop := b.stop
		b.mu.Unlock()

		remaining := time.Until(deadline)
		var timer *time.Timer
		var timerCh <-chan time.Time
		if remaining > 0 {
			timer = time.NewTimer(remaining)
			timerCh = timer.C
		} else {
			timerCh = make(chan time.Time)
		}
		select {
		case <-ch:
			if timer != nil {
				timer.Stop()
			}
		case <-timerCh:
			b.mu.Lock()
			done := b.completed == b.accepted
			b.mu.Unlock()
			if done {
				return nil
			}
			return ErrDrainTimeout
		case <-stop:
			if timer != nil {
				timer.Stop()
			}
			return ErrClosed
		}
	}
}

// Submit enqueues text for broadcast against the current target snapshot and
// returns its sequence. It rejects submissions while a switch is in progress.
func (b *Broadcaster) Submit(text string) (uint64, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return 0, ErrClosed
	}
	if b.switching {
		b.mu.Unlock()
		return 0, ErrUpdatingAgents
	}
	b.seq++
	seq := b.seq
	b.accepted++
	snapshot := append([]Target(nil), b.targets...)
	b.mu.Unlock()

	select {
	case b.queue <- queueItem{seq: seq, text: text, targets: snapshot}:
		return seq, nil
	case <-b.stop:
		return 0, ErrClosed
	}
}

// Results returns the channel of completed broadcast results.
func (b *Broadcaster) Results() <-chan domain.BroadcastResult { return b.results }

// Shutdown stops accepting new messages and cancels queued (not-yet-started)
// items. An in-flight batch completes normally. Safe to call multiple times;
// it also unblocks a pending switch drain.
func (b *Broadcaster) Shutdown() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	b.mu.Unlock()
	close(b.stop)
	<-b.done
}

func (b *Broadcaster) worker() {
	defer close(b.done)
	for {
		select {
		case item := <-b.queue:
			b.process(item)
		case <-b.stop:
			return
		}
	}
}

// process fans one item out to all targets of its immutable snapshot
// concurrently and waits for all submissions before emitting the result (so
// batches never overtake).
func (b *Broadcaster) process(item queueItem) {
	ctx, cancel := context.WithTimeout(context.Background(), b.promptTimeout)
	defer cancel()

	results := make([]domain.TargetResult, len(item.targets))
	var wg sync.WaitGroup
	for i, t := range item.targets {
		wg.Add(1)
		go func(i int, t Target) {
			defer wg.Done()
			r := domain.TargetResult{AgentID: t.AgentID, RuntimeName: t.RuntimeName}
			if _, err := b.client.PromptAgent(ctx, t.RuntimeName, item.text); err != nil {
				r.OK = false
				r.ErrCode = herdr.Code(err)
				if r.ErrCode == "" {
					r.ErrCode = "prompt_failed"
				}
				r.ErrMsg = err.Error()
			} else {
				r.OK = true
			}
			results[i] = r
		}(i, t)
	}
	wg.Wait()

	b.mu.Lock()
	b.completed++
	if b.switching {
		close(b.batchDone)
		b.batchDone = make(chan struct{})
	}
	b.mu.Unlock()

	b.results <- domain.BroadcastResult{Sequence: item.seq, Results: results}
}
