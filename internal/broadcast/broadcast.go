// Package broadcast implements the FIFO broadcast core: one message is fanned
// out concurrently to every target, and batches are processed in order.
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

const defaultPromptTimeout = 30 * time.Second

// Broadcaster fans out messages to a fixed set of agent targets in FIFO order.
type Broadcaster struct {
	client        herdr.Client
	targets       []string
	promptTimeout time.Duration

	queue   chan queueItem
	results chan domain.BroadcastResult
	stop    chan struct{}
	done    chan struct{}

	mu     sync.Mutex
	seq    uint64
	closed bool
}

type queueItem struct {
	seq  uint64
	text string
}

// New creates a broadcaster and starts its worker.
func New(client herdr.Client, targets []string, promptTimeout time.Duration) *Broadcaster {
	if promptTimeout <= 0 {
		promptTimeout = defaultPromptTimeout
	}
	b := &Broadcaster{
		client:        client,
		targets:       append([]string(nil), targets...),
		promptTimeout: promptTimeout,
		queue:         make(chan queueItem),
		results:       make(chan domain.BroadcastResult, 64),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
	}
	go b.worker()
	return b
}

// Submit enqueues text for broadcast and returns its sequence. It does not
// wait for the submission to complete.
func (b *Broadcaster) Submit(text string) (uint64, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return 0, ErrClosed
	}
	b.seq++
	seq := b.seq
	b.mu.Unlock()

	select {
	case b.queue <- queueItem{seq: seq, text: text}:
		return seq, nil
	case <-b.stop:
		return 0, ErrClosed
	}
}

// Results returns the channel of completed broadcast results.
func (b *Broadcaster) Results() <-chan domain.BroadcastResult { return b.results }

// Shutdown stops accepting new messages and cancels queued (not-yet-started)
// items. An in-flight batch completes normally. Safe to call multiple times.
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

// process fans one item out to all targets concurrently and waits for all
// submissions before emitting the result (so batches never overtake).
func (b *Broadcaster) process(item queueItem) {
	ctx, cancel := context.WithTimeout(context.Background(), b.promptTimeout)
	defer cancel()

	results := make([]domain.TargetResult, len(b.targets))
	var wg sync.WaitGroup
	for i, target := range b.targets {
		wg.Add(1)
		go func(i int, target string) {
			defer wg.Done()
			r := domain.TargetResult{Target: target}
			if _, err := b.client.PromptAgent(ctx, target, item.text); err != nil {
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
		}(i, target)
	}
	wg.Wait()

	b.results <- domain.BroadcastResult{Sequence: item.seq, Results: results}
}
