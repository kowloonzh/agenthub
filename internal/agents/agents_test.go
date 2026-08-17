package agents

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func TestRuntimeNamePerAgentAndGeneration(t *testing.T) {
	names := map[string]bool{}
	seen := 0
	for _, agentID := range []string{"codex", "claude", "codex-deepseek", "pi"} {
		for gen := uint64(1); gen <= 5; gen++ {
			n := RuntimeName("deadbeef", agentID, gen)
			if names[n] {
				t.Fatalf("duplicate runtime name %q", n)
			}
			names[n] = true
			seen++
			if !strings.Contains(n, "deadbeef") {
				t.Fatalf("name %q missing run id", n)
			}
			if len(n) > 32 {
				t.Fatalf("name %q exceeds 32 chars", n)
			}
		}
	}
	if seen != 20 {
		t.Fatalf("seen = %d, want 20", seen)
	}
	// Names must not depend on spatial position: re-enabling the same agent
	// only bumps the generation.
	n1 := RuntimeName("run", "codex", 1)
	n2 := RuntimeName("run", "codex", 2)
	if n1 == n2 || !strings.HasSuffix(n2, "_g2") {
		t.Fatalf("generation must advance the name: %q vs %q", n1, n2)
	}
	if RuntimeName("run1", "codex", 1) == RuntimeName("run2", "codex", 1) {
		t.Fatal("different run ids must produce different names")
	}
}

func TestAgentTokenReadableForFixtureIDs(t *testing.T) {
	if got := AgentToken("codex-deepseek"); got != "codex-deepseek" {
		t.Fatalf("token = %q, want codex-deepseek", got)
	}
	if got := AgentToken("claude"); got != "claude" {
		t.Fatalf("token = %q", got)
	}
	// Very long IDs produce a bounded token.
	long := "this-is-an-extremely-long-agent-id-xxxxxxxxxx"
	tok := AgentToken(long)
	if len(tok) > 15 {
		t.Fatalf("long token = %q (%d chars)", tok, len(tok))
	}
	if tok == long {
		t.Fatal("long id must be shortened")
	}
	// Two distinct long ids with a shared prefix must not collide.
	other := AgentToken("this-is-an-extremely-long-agent-id-yyyyyyyyyy")
	if tok == other {
		t.Fatalf("long tokens collided: %q", tok)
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

func TestStartAllPassesArgsVerbatim(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, InteractiveReady: true}, nil
	}
	wantArgs := []string{"--profile", "deepseek", "$HOME/not expanded", "a b", "~", "&&"}
	specs := []StartSpec{
		{Kind: "codex", Name: "ah_x_s1_g1", PaneID: "p1", Args: wantArgs},
		{Kind: "claude", Name: "ah_x_s2_g1", PaneID: "p2"},
	}
	if _, err := StartAll(context.Background(), c, specs); err != nil {
		t.Fatal(err)
	}
	starts := c.StartCalls()
	if len(starts) != 2 {
		t.Fatalf("starts = %d, want 2", len(starts))
	}
	byName := map[string]herdr.StartAgentRequest{}
	for _, s := range starts {
		byName[s.Name] = s
	}
	codexReq, ok := byName["ah_x_s1_g1"]
	if !ok {
		t.Fatalf("missing codex start: %+v", starts)
	}
	if codexReq.Kind != "codex" || !reflect.DeepEqual(codexReq.Args, wantArgs) {
		t.Fatalf("codex start = %+v", codexReq)
	}
	claudeReq, ok := byName["ah_x_s2_g1"]
	if !ok {
		t.Fatalf("missing claude start: %+v", starts)
	}
	if claudeReq.Kind != "claude" || claudeReq.Args != nil {
		t.Fatalf("claude start = %+v", claudeReq)
	}
}

func TestStartAllDefensivelyCopiesArgs(t *testing.T) {
	c := &herdrmock.Client{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, InteractiveReady: true}, nil
	}
	args := []string{"--profile", "deepseek"}
	specs := []StartSpec{
		{Kind: "codex", Name: "ah_x_s1_g1", PaneID: "p1", Args: args},
	}
	if _, err := StartAll(context.Background(), c, specs); err != nil {
		t.Fatal(err)
	}
	// Mutate the caller's slice after start returned; the recorded request
	// must be unaffected.
	args[0] = "mutated"
	got := c.StartCalls()[0].Args
	if got[0] != "--profile" || got[1] != "deepseek" {
		t.Fatalf("recorded args were mutated: %v", got)
	}
}

func TestStartAllSameKindDistinctNames(t *testing.T) {
	c := &herdrmock.Client{}
	var mu sync.Mutex
	names := map[string]bool{}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		mu.Lock()
		names[req.Name] = true
		mu.Unlock()
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, InteractiveReady: true}, nil
	}
	specs := []StartSpec{
		{Kind: "codex", Name: RuntimeName("runid", "codex", 1), PaneID: "p1"},
		{Kind: "codex", Name: RuntimeName("runid", "codex-deepseek", 1), PaneID: "p3"},
	}
	if _, err := StartAll(context.Background(), c, specs); err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 {
		t.Fatalf("names = %v, want 2 distinct", names)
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
		{Kind: "codex", Name: "n1", PaneID: "p1"},
		{Kind: "claude", Name: "n2", PaneID: "p2"},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err == nil {
		t.Fatal("expected error")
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
		{Kind: "codex", Name: "ah_x_s1_g1", PaneID: "p1", Timeout: 5 * time.Second},
	}
	results, err := StartAll(context.Background(), c, specs)
	if err != nil {
		t.Fatal(err)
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
		{Kind: "codex", Name: "ah_x_s1_g1", PaneID: "p1", Timeout: 100 * time.Millisecond},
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
		{Kind: "codex", Name: "ah_x_s1_g1", PaneID: "p1", Timeout: 5 * time.Second},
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
		return &herdr.AgentInfo{Name: req.Name, InteractiveReady: true}, nil
	}
	specs := []StartSpec{
		{Kind: "codex", Name: "a", PaneID: "p1"},
		{Kind: "claude", Name: "b", PaneID: "p2"},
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

func TestAgentStatusStoreIgnoresOldGeneration(t *testing.T) {
	s := NewAgentStatusStore()
	s.Update(domain.AgentStatusUpdate{AgentID: "claude", Generation: 1, Status: domain.StatusWorking})
	// The same agent is re-enabled with a new generation.
	s.Update(domain.AgentStatusUpdate{AgentID: "claude", Generation: 2, Status: domain.StatusIdle})
	// A stale generation-1 event must not overwrite the current instance.
	s.Update(domain.AgentStatusUpdate{AgentID: "claude", Generation: 1, Status: domain.StatusBlocked})
	got, ok := s.Get("claude")
	if !ok {
		t.Fatal("claude status missing")
	}
	if got.Status != domain.StatusIdle || got.Generation != 2 {
		t.Fatalf("claude = %+v, want idle gen 2", got)
	}
	// Within the same generation, later events win.
	s.Update(domain.AgentStatusUpdate{AgentID: "claude", Generation: 2, Status: domain.StatusWorking})
	got, _ = s.Get("claude")
	if got.Status != domain.StatusWorking {
		t.Fatalf("claude = %+v, want working", got)
	}
	// Empty updates are ignored.
	s.Update(domain.AgentStatusUpdate{})
	if _, ok := s.Get("nope"); ok {
		t.Fatal("empty update must not create an entry")
	}
}

func TestAgentStatusStoreUnavailableIsTerminalPerGeneration(t *testing.T) {
	s := NewAgentStatusStore()
	s.Update(domain.AgentStatusUpdate{AgentID: "codex", Generation: 1, Status: domain.StatusUnavailable})
	s.Update(domain.AgentStatusUpdate{AgentID: "codex", Generation: 1, Status: domain.StatusIdle})
	got, _ := s.Get("codex")
	if got.Status != domain.StatusUnavailable {
		t.Fatalf("status = %q, want unavailable (terminal)", got.Status)
	}
	// A new generation can recover.
	s.Update(domain.AgentStatusUpdate{AgentID: "codex-deepseek", Generation: 2, Status: domain.StatusIdle})
	got, _ = s.Get("codex-deepseek")
	if got.Status != domain.StatusIdle || got.Generation != 2 {
		t.Fatalf("codex-deepseek = %+v, want idle gen 2", got)
	}
}
