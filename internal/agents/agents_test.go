package agents

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func TestNamesUniqueAndBounded(t *testing.T) {
	codex, claude := Names("deadbeef")
	if codex == claude {
		t.Fatal("codex and claude names must differ")
	}
	for _, n := range []string{codex, claude} {
		if len(n) > 32 {
			t.Fatalf("name %q exceeds 32 chars", n)
		}
		if !strings.Contains(n, "deadbeef") {
			t.Fatalf("name %q missing run id", n)
		}
	}
	other, _ := Names("00000001")
	if other == codex {
		t.Fatal("different run ids must produce different names")
	}
}

func TestGenerateRunID(t *testing.T) {
	id, err := GenerateRunID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 8 {
		t.Fatalf("run id length = %d, want 8", len(id))
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			t.Fatalf("run id %q is not hex", id)
		}
	}
}

func TestStartAllSuccess(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "ah_x_codex", PaneID: "p1"},
		{Kind: domain.KindClaude, Name: "ah_x_claude", PaneID: "p2"},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("unexpected error: %v", r.Err)
		}
		if r.Agent == nil {
			t.Fatal("agent should be set")
		}
	}
}

func TestStartAllPartialFailure(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.Kind == "claude" {
			return nil, errors.New("claude boom")
		}
		return &herdr.AgentInfo{Name: req.Name}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "ah_x_codex", PaneID: "p1"},
		{Kind: domain.KindClaude, Name: "ah_x_claude", PaneID: "p2"},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	failed := 0
	for _, r := range results {
		if r.Err != nil {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("failed = %d, want 1", failed)
	}
}

func TestStartAllWaitsForInteractiveReady(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		// agent.start returns "launch_pending" (not ready)
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	var mu sync.Mutex
	readyPolls := 0
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		mu.Lock()
		readyPolls++
		n := readyPolls
		mu.Unlock()
		if n < 3 {
			return &herdr.AgentInfo{Name: target, LaunchPending: true}, nil
		}
		return &herdr.AgentInfo{Name: target, InteractiveReady: true}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "ah_x_codex", PaneID: "p1", Timeout: 5 * time.Second},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	if results[0].Err != nil {
		t.Fatalf("unexpected error: %v", results[0].Err)
	}
	if results[0].Agent == nil || !results[0].Agent.InteractiveReady {
		t.Fatalf("agent should be interactive-ready, got %+v", results[0].Agent)
	}
}

func TestStartAllReadyTimeout(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: target, LaunchPending: true}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "ah_x_codex", PaneID: "p1", Timeout: 100 * time.Millisecond},
	}
	_, err := StartAll(context.Background(), c, specs)
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestStartAllRetriesAgentPaneBusy(t *testing.T) {
	c := &herdrmock.Client{}
	var mu sync.Mutex
	starts := 0
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		mu.Lock()
		starts++
		n := starts
		mu.Unlock()
		if n < 3 {
			return nil, &herdr.Error{Code: "agent_pane_busy", Message: "not an available shell"}
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: target, InteractiveReady: true}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "ah_x_codex", PaneID: "p1", Timeout: 5 * time.Second},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("results = %+v", results)
	}
	if starts < 3 {
		t.Fatalf("agent.start retried %d times, want >= 3", starts)
	}
}

func TestStartAllIsConcurrent(t *testing.T) {
	c := &herdrmock.Client{}
	var mu sync.Mutex
	entered := 0
	gate := make(chan struct{})
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		mu.Lock()
		entered++
		mu.Unlock()
		<-gate
		return &herdr.AgentInfo{Name: req.Name}, nil
	}
	specs := []StartSpec{
		{Kind: domain.KindCodex, Name: "a", PaneID: "p1"},
		{Kind: domain.KindClaude, Name: "b", PaneID: "p2"},
	}

	done := make(chan struct{})
	go func() {
		StartAll(context.Background(), c, specs)
		close(done)
	}()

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
			t.Fatal("both agents did not start concurrently")
		case <-time.After(5 * time.Millisecond):
		}
	}
	close(gate)
	<-done
}
