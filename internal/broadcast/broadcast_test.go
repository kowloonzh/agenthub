package broadcast

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func targets(ids ...string) []Target {
	var out []Target
	for _, id := range ids {
		out = append(out, Target{AgentID: "agent" + id, RuntimeName: "rn" + id})
	}
	return out
}

func promptTexts(calls []herdrmock.PromptCall, runtimeName string) []string {
	var out []string
	for _, c := range calls {
		if c.Target == runtimeName {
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
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))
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
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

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

	r0 := promptTexts(c.PromptCalls(), "rn0")
	r1 := promptTexts(c.PromptCalls(), "rn1")
	if len(r0) != 2 || r0[0] != "A" || r0[1] != "B" {
		t.Fatalf("target 0 order = %v, want [A B]", r0)
	}
	if len(r1) != 2 || r1[0] != "A" || r1[1] != "B" {
		t.Fatalf("target 1 order = %v, want [A B]", r1)
	}
}

func TestPartialFailurePreservesOtherSide(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		if target == "rn1" {
			return nil, &herdr.Error{Code: "agent_prompt_stalled", Message: "stalled"}
		}
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))
	defer b.Shutdown()

	b.Submit("hi")
	r := <-b.Results()

	if len(r.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(r.Results))
	}
	byName := map[string]domain.TargetResult{}
	for _, tr := range r.Results {
		byName[tr.RuntimeName] = tr
	}
	if !byName["rn0"].OK {
		t.Fatal("target 0 should succeed")
	}
	if byName["rn1"].OK || byName["rn1"].ErrCode != "agent_prompt_stalled" {
		t.Fatalf("target 1 = %+v", byName["rn1"])
	}
	// Results must carry agent identity.
	if byName["rn0"].AgentID != "agent0" {
		t.Fatalf("target 0 identity = %+v", byName["rn0"])
	}
}

func TestSlowSideDoesNotOvertakeNextBatch(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		if target == "rn0" {
			time.Sleep(150 * time.Millisecond)
		}
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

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

	r0 := promptTexts(c.PromptCalls(), "rn0")
	if len(r0) != 2 || r0[0] != "A" || r0[1] != "B" {
		t.Fatalf("target 0 order = %v, want [A B]", r0)
	}
}

func TestShutdownRejectsNewMessages(t *testing.T) {
	c := &herdrmock.Client{}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))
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
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	b.Submit("A")
	<-started
	b.Shutdown()

	r := <-b.Results()
	if r.Sequence != 1 || len(r.Results) != 2 {
		t.Fatalf("result = %+v", r)
	}
}

// ---- v2: dynamic targets and switch barrier ----

func TestSubmitBeforeSwitchGoesToOldTargets(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	if _, err := b.Submit("A"); err != nil {
		t.Fatal(err)
	}
	<-b.Results()

	if err := b.BeginMutation(time.Second); err != nil {
		t.Fatal(err)
	}
	b.EndMutation(targets("2", "3")) // replace with entirely new runtime names
	if _, err := b.Submit("B"); err != nil {
		t.Fatal(err)
	}
	<-b.Results()
	b.Shutdown()

	old0 := promptTexts(c.PromptCalls(), "rn0")
	old1 := promptTexts(c.PromptCalls(), "rn1")
	new2 := promptTexts(c.PromptCalls(), "rn2")
	new3 := promptTexts(c.PromptCalls(), "rn3")
	if len(old0) != 1 || old0[0] != "A" {
		t.Fatalf("old target rn0 = %v, want [A]", old0)
	}
	if len(old1) != 1 || old1[0] != "A" {
		t.Fatalf("old target rn1 = %v, want [A]", old1)
	}
	if len(new2) != 1 || new2[0] != "B" {
		t.Fatalf("new target rn2 = %v, want [B]", new2)
	}
	if len(new3) != 1 || new3[0] != "B" {
		t.Fatalf("new target rn3 = %v, want [B]", new3)
	}
}

func TestSubmitDuringSwitchRejected(t *testing.T) {
	c := &herdrmock.Client{}
	var once sync.Once
	started := make(chan struct{})
	gate := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		once.Do(func() { close(started) })
		<-gate
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	if _, err := b.Submit("A"); err != nil {
		t.Fatal(err)
	}
	<-started // A is in-flight and gated

	drained := make(chan error, 1)
	go func() { drained <- b.BeginMutation(time.Second) }()

	// Give BeginSwitch a moment to enter switching mode, then verify rejects.
	time.Sleep(50 * time.Millisecond)
	if _, err := b.Submit("B"); !errors.Is(err, ErrUpdatingAgents) {
		t.Fatalf("submit during switch err = %v, want ErrUpdatingAgents", err)
	}

	close(gate)
	if err := <-drained; err != nil {
		t.Fatal(err)
	}
	b.EndMutation(targets("0", "1"))
	b.Shutdown()
}

func TestSwitchAbortKeepsOldTargets(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	if err := b.BeginMutation(time.Second); err != nil {
		t.Fatal(err)
	}
	b.EndMutation(nil) // abort: keep old targets

	if _, err := b.Submit("after"); err != nil {
		t.Fatal(err)
	}
	<-b.Results()
	b.Shutdown()

	r0 := promptTexts(c.PromptCalls(), "rn0")
	if len(r0) != 1 || r0[0] != "after" {
		t.Fatalf("old target rn0 = %v, want [after]", r0)
	}
	if len(c.PromptCalls()) != 2 {
		t.Fatalf("prompts = %+v, want exactly the two old targets", c.PromptCalls())
	}
}

func TestDrainWaitsForSlowBatch(t *testing.T) {
	c := &herdrmock.Client{}
	var once sync.Once
	started := make(chan struct{})
	gate := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		once.Do(func() { close(started) })
		<-gate
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	b.Submit("A")
	<-started

	switched := make(chan error, 1)
	go func() { switched <- b.BeginMutation(2 * time.Second) }()

	select {
	case err := <-switched:
		t.Fatalf("BeginSwitch returned before drain completed: %v", err)
	case <-time.After(100 * time.Millisecond):
		// still draining as expected
	}
	close(gate)
	select {
	case err := <-switched:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BeginSwitch did not finish after drain")
	}
	b.EndMutation(targets("0", "1"))
	b.Shutdown()
}

func TestDrainTimeoutReturnsErrorAndAcceptsResume(t *testing.T) {
	c := &herdrmock.Client{}
	blocked := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		<-blocked
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	b.Submit("A") // in-flight, blocked forever
	time.Sleep(50 * time.Millisecond)

	if err := b.BeginMutation(50 * time.Millisecond); err == nil {
		t.Fatal("expected drain timeout error")
	}
	b.EndMutation(nil) // abort switch; acceptances resume
	close(blocked)

	select {
	case <-b.Results():
	case <-time.After(2 * time.Second):
		t.Fatal("gated batch never completed")
	}

	if _, err := b.Submit("after"); err != nil {
		t.Fatalf("submit after aborted switch: %v", err)
	}
	select {
	case <-b.Results():
	case <-time.After(2 * time.Second):
		t.Fatal("no result for post-abort submit")
	}
	b.Shutdown()
}

func TestShutdownUnblocksPendingSwitch(t *testing.T) {
	c := &herdrmock.Client{}
	blocked := make(chan struct{})
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		<-blocked
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	b.Submit("A") // in-flight and gated
	time.Sleep(50 * time.Millisecond)

	switched := make(chan error, 1)
	go func() { switched <- b.BeginMutation(5 * time.Second) }()
	time.Sleep(50 * time.Millisecond)

	shutdownDone := make(chan struct{})
	go func() { b.Shutdown(); close(shutdownDone) }()
	time.Sleep(50 * time.Millisecond)

	// The pending switch must abort once shutdown starts.
	select {
	case err := <-switched:
		if err == nil {
			t.Fatal("BeginSwitch should fail after shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BeginSwitch did not unblock after shutdown")
	}
	// Unblock the in-flight batch so Shutdown itself can finish.
	close(blocked)
	select {
	case <-shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not complete after batch unblocked")
	}
}

func TestTargetSnapshotImmutablePerBatch(t *testing.T) {
	c := &herdrmock.Client{}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	b := New(c, time.Second)
	b.SetTargets(targets("0", "1"))

	if _, err := b.Submit("A"); err != nil {
		t.Fatal(err)
	}
	<-b.Results()
	if err := b.BeginMutation(time.Second); err != nil {
		t.Fatal(err)
	}
	b.EndMutation(targets("1"))
	b.Shutdown()

	got := c.PromptCalls()
	// Exactly one batch was sent, to the old two targets.
	if len(got) != 2 {
		t.Fatalf("prompts = %+v", got)
	}
}

func TestTargetsSnapshotReturnsCopy(t *testing.T) {
	b := New(&herdrmock.Client{}, time.Second)
	b.SetTargets(targets("0", "1"))
	got := b.Targets()
	got[0].RuntimeName = "mutated"
	again := b.Targets()
	if again[0].RuntimeName == "mutated" {
		t.Fatal("Targets() must return a copy")
	}
	if !reflect.DeepEqual(again, targets("0", "1")) {
		t.Fatalf("targets = %+v", again)
	}
}
