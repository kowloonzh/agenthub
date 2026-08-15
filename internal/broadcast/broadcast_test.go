package broadcast

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func targetsFor(prefix string, calls []herdrmock.PromptCall) []string {
	var out []string
	for _, c := range calls {
		if c.Target == prefix {
			out = append(out, c.Text)
		}
	}
	return out
}

func TestSingleMessageFansOutConcurrently(t *testing.T) {
	c := &herdrmock.Client{}
	var mu sync.Mutex
	entered := 0
	gate := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		mu.Lock()
		entered++
		mu.Unlock()
		<-gate
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)
	defer b.Shutdown()

	go func() { b.Submit("hi") }()

	deadline := time.After(2 * time.Second)
	for {
		mu.Lock()
		n := entered
		mu.Unlock()
		if n == 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("both targets did not receive the message concurrently")
		case <-time.After(5 * time.Millisecond):
		}
	}
	close(gate)
}

func TestRapidMessagesKeepOrderPerTarget(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)

	if _, err := b.Submit("A"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit("B"); err != nil {
		t.Fatal(err)
	}

	var got []domain.BroadcastResult
	timeout := time.After(2 * time.Second)
	for len(got) < 2 {
		select {
		case r := <-b.Results():
			got = append(got, r)
		case <-timeout:
			t.Fatal("timed out waiting for results")
		}
	}
	b.Shutdown()

	codex := targetsFor("codex", c.PromptCalls())
	claude := targetsFor("claude", c.PromptCalls())
	if len(codex) != 2 || codex[0] != "A" || codex[1] != "B" {
		t.Fatalf("codex order = %v, want [A B]", codex)
	}
	if len(claude) != 2 || claude[0] != "A" || claude[1] != "B" {
		t.Fatalf("claude order = %v, want [A B]", claude)
	}
}

func TestPartialFailurePreservesOtherSide(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		if target == "claude" {
			return nil, &herdr.Error{Code: "agent_prompt_stalled", Message: "stalled"}
		}
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)
	defer b.Shutdown()

	b.Submit("hi")
	r := <-b.Results()

	if len(r.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(r.Results))
	}
	byTarget := map[string]domain.TargetResult{}
	for _, tr := range r.Results {
		byTarget[tr.Target] = tr
	}
	if !byTarget["codex"].OK {
		t.Fatal("codex should succeed")
	}
	if byTarget["claude"].OK {
		t.Fatal("claude should fail")
	}
	if byTarget["claude"].ErrCode != "agent_prompt_stalled" {
		t.Fatalf("claude err code = %q", byTarget["claude"].ErrCode)
	}
}

func TestSlowSideDoesNotOvertakeNextBatch(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		if target == "codex" {
			time.Sleep(150 * time.Millisecond)
		}
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)

	b.Submit("A")
	b.Submit("B")

	var got []domain.BroadcastResult
	timeout := time.After(3 * time.Second)
	for len(got) < 2 {
		select {
		case r := <-b.Results():
			got = append(got, r)
		case <-timeout:
			t.Fatal("timed out")
		}
	}
	b.Shutdown()

	// Despite codex being slow, B must not overtake A per target.
	codex := targetsFor("codex", c.PromptCalls())
	if len(codex) != 2 || codex[0] != "A" || codex[1] != "B" {
		t.Fatalf("codex order = %v, want [A B]", codex)
	}
}

func TestShutdownRejectsNewMessages(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)
	b.Shutdown()

	if _, err := b.Submit("hi"); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestInFlightBatchCompletesAfterShutdown(t *testing.T) {
	c := &herdrmock.Client{}
	var once sync.Once
	started := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		once.Do(func() { close(started) })
		time.Sleep(100 * time.Millisecond)
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, []string{"codex", "claude"}, time.Second)

	b.Submit("A")
	<-started // A is now in-flight
	b.Shutdown()

	r := <-b.Results()
	if r.Sequence != 1 {
		t.Fatalf("sequence = %d, want 1", r.Sequence)
	}
	if len(r.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(r.Results))
	}
}
