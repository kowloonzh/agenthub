package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

const fixture4 = `version = 1
initial_agents = ["codex", "claude"]

[[agents]]
id = "codex"
label = "Codex"
kind = "codex"
args = []

[[agents]]
id = "claude"
label = "Claude"
kind = "claude"
args = []

[[agents]]
id = "codex-deepseek"
label = "codex-deepseek"
kind = "codex"
args = ["--profile", "deepseek"]

[[agents]]
id = "pi"
label = "pi"
kind = "pi"
args = []
`

func baseEnv() preflight.Env {
	return preflight.Env{
		HerdrEnv:    "1",
		SocketPath:  "/tmp/herdr.sock",
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/home/u/proj",
	}
}

func mustLoad(t *testing.T, content string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	p := dir + "/config.toml"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// scriptedClient simulates a single-pane tab where splits return sequential
// pane ids and the layout reading order always matches creation order.
func scriptedClient() *herdrmock.Client {
	c := &herdrmock.Client{}
	var n int
	created := []string{}
	closedPanes := map[string]bool{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return &herdr.Snapshot{
			Version:    "0.8.0",
			Protocol:   19,
			Workspaces: []herdr.WorkspaceInfo{{WorkspaceID: "w1"}},
			Tabs:       []herdr.TabInfo{{TabID: "w1:t1", WorkspaceID: "w1"}},
			Layouts: []herdr.Layout{{
				WorkspaceID: "w1", TabID: "w1:t1", Area: herdr.Rect{Height: 61},
				Panes: []herdr.LayoutPane{{PaneID: "w1:p1"}},
			}},
		}, nil
	}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		n++
		id := fmt.Sprintf("p%d", n)
		created = append(created, id)
		return &herdr.PaneInfo{PaneID: id}, nil
	}
	c.LayoutFn = func(ctx context.Context, paneID string) (*herdr.Layout, error) {
		panes := []herdr.LayoutPane{{PaneID: "w1:p1", Rect: herdr.Rect{X: 0, Y: 100, Width: 100, Height: 7}}}
		idx := 0
		for _, id := range created {
			if closedPanes[id] {
				continue
			}
			panes = append(panes, herdr.LayoutPane{PaneID: id, Rect: herdr.Rect{X: idx, Y: idx, Width: 10, Height: 10}})
			idx++
		}
		return &herdr.Layout{Panes: panes}, nil
	}
	c.CloseFn = func(ctx context.Context, paneID string) error {
		closedPanes[paneID] = true
		return nil
	}
	c.SwapFn = func(ctx context.Context, a, b string) (*herdr.SwapResult, error) {
		return &herdr.SwapResult{Changed: true}, nil
	}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: target, InteractiveReady: true}, nil
	}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		return herdrmock.NewSubscription(), nil
	}
	return c
}

func setupApp(t *testing.T, cfg *config.Config) (*App, *herdrmock.Client) {
	t.Helper()
	if cfg == nil {
		cfg = mustLoad(t, fixture4)
	}
	c := scriptedClient()
	a := New(c, baseEnv(), cfg)
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown() })
	return a, c
}

func activeIDs(a *App) []string {
	active := a.ActiveAgents()
	out := make([]string, 0, len(active))
	for _, aa := range active {
		out = append(out, aa.Definition.ID)
	}
	return out
}

func startsByPane(c *herdrmock.Client) map[string]herdr.StartAgentRequest {
	out := map[string]herdr.StartAgentRequest{}
	for _, s := range c.StartCalls() {
		out[s.PaneID] = s
	}
	return out
}

func TestSetupSingleAgent(t *testing.T) {
	cfg := mustLoad(t, `version = 1
[[agents]]
id = "pi"
kind = "pi"
`)
	c := scriptedClient()
	a := New(c, baseEnv(), cfg)
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"pi"}) {
		t.Fatalf("active = %v", got)
	}
	starts := c.StartCalls()
	if len(starts) != 1 || starts[0].Kind != "pi" {
		t.Fatalf("starts = %+v", starts)
	}
}

func TestSetupDefaultStartsFirstTwo(t *testing.T) {
	a, c := setupApp(t, nil)
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	if len(c.StartCalls()) != 2 {
		t.Fatalf("starts = %d, want 2", len(c.StartCalls()))
	}
	kinds := map[string]int{}
	for _, s := range c.StartCalls() {
		kinds[s.Kind]++
	}
	if kinds["codex"] != 1 || kinds["claude"] != 1 {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestSetupInitialThree(t *testing.T) {
	cfg := mustLoad(t, `version = 1
initial_agents = ["codex", "claude", "pi"]
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
[[agents]]
id = "codex-deepseek"
kind = "codex"
[[agents]]
id = "pi"
kind = "pi"
`)
	a, c := setupApp(t, cfg)
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("active = %v", got)
	}
	if len(c.StartCalls()) != 3 {
		t.Fatalf("starts = %d, want 3", len(c.StartCalls()))
	}
	// Pane order follows catalog order.
	slots := a.ActiveAgents()
	for i, id := range []string{"codex", "claude", "pi"} {
		if slots[i].Definition.ID != id {
			t.Fatalf("order = %v", activeIDs(a))
		}
	}
}

func TestSetupStartFailureCleansAllOwnedPanes(t *testing.T) {
	c := scriptedClient()
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.Kind == "claude" {
			return nil, errors.New("claude boom")
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	a := New(c, baseEnv(), mustLoad(t, fixture4))
	if err := a.Setup(context.Background()); err == nil {
		t.Fatal("expected start failure")
	}
	// All created panes (p1 agent area + p2 candidate) closed.
	if len(c.Closes) != 2 {
		t.Fatalf("closes = %v, want 2", c.Closes)
	}
	if a.layout.Ownership().Owns("w1:p1") {
		t.Fatal("source pane must never be owned")
	}
}

func TestEnableGrowsActiveSet(t *testing.T) {
	a, c := setupApp(t, nil)
	// 2->3
	if err := a.EnableAgent(context.Background(), "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek"}) {
		t.Fatalf("active = %v", got)
	}
	// 3->4
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}
	// Verify the starts carried exact kinds and args.
	starts := startsByPane(c)
	var deepseek, pi herdr.StartAgentRequest
	for pane, s := range starts {
		switch s.Kind {
		case "codex":
			if len(s.Args) == 2 {
				deepseek = s
			}
		case "pi":
			pi = s
		}
		_ = pane
	}
	if deepseek.Kind != "codex" || !reflect.DeepEqual(deepseek.Args, []string{"--profile", "deepseek"}) {
		t.Fatalf("codex-deepseek start = %+v", deepseek)
	}
	if pi.Kind != "pi" || pi.Args != nil {
		t.Fatalf("pi start = %+v", pi)
	}
}

func TestEnableRejects(t *testing.T) {
	a, _ := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "codex"); err == nil {
		t.Fatal("enabling an active agent must fail")
	}
	if err := a.EnableAgent(context.Background(), "missing"); err == nil {
		t.Fatal("unknown definition must fail")
	}
	// Re-enabling after a full enable cycle still rejects once active.
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("duplicate active must fail")
	}
}

func TestEnableNonLastCatalogPositionCanonicalizes(t *testing.T) {
	a, c := setupApp(t, nil)
	// [codex, claude] -> disable claude -> [codex]
	if err := a.DisableAgent(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	// -> enable codex-deepseek -> [codex, codex-deepseek]
	if err := a.EnableAgent(context.Background(), "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	// Re-enable claude: it sits at catalog index 1, not the end, so the split
	// leaves the layout in creation order and the §13 step-9 canonicalization
	// must swap panes to restore catalog order.
	var swaps [][2]string
	c.SwapFn = func(ctx context.Context, a2, b string) (*herdr.SwapResult, error) {
		swaps = append(swaps, [2]string{a2, b})
		return &herdr.SwapResult{Changed: true}, nil
	}
	if err := a.EnableAgent(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek"}) {
		t.Fatalf("active = %v", got)
	}
	if len(swaps) == 0 {
		t.Fatal("expected canonicalization swap when enabling a non-last catalog agent")
	}
}

func TestEnableCanonicalizeFailureRollsBackCandidate(t *testing.T) {
	a, c := setupApp(t, nil)
	if err := a.DisableAgent(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	if err := a.EnableAgent(context.Background(), "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	// Make every canonicalization swap fail so the enable must roll back.
	c.SwapFn = func(ctx context.Context, a2, b string) (*herdr.SwapResult, error) {
		return nil, errors.New("swap boom")
	}
	if err := a.EnableAgent(context.Background(), "claude"); err == nil {
		t.Fatal("expected canonicalize failure")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "codex-deepseek"}) {
		t.Fatalf("active = %v", got)
	}
	own := a.layout.Ownership()
	for _, id := range own.CreatedPaneIDs() {
		if id == "p4" {
			t.Fatal("candidate pane must be closed after failed canonicalize")
		}
	}
}

func TestEnableSplitFailureRollsBack(t *testing.T) {
	a, c := setupApp(t, nil)
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		return nil, errors.New("split boom")
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected split failure")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	if len(c.Closes) != 0 {
		t.Fatalf("closes = %v, want none", c.Closes)
	}
	// Old targets intact: next broadcast goes to codex + claude.
	if _, err := a.Submit("still"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-a.Results():
		if len(r.Results) != 2 {
			t.Fatalf("results = %d", len(r.Results))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no broadcast result")
	}
}

func TestEnableStartFailureClosesCandidate(t *testing.T) {
	a, c := setupApp(t, nil)
	// The third split creates the candidate (p3).
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.PaneID == "p3" {
			return nil, errors.New("start boom")
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected start failure")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	// Candidate p3 was closed; ownership back to two panes.
	own := a.layout.Ownership()
	if own.Owns("p3") || len(own.CreatedPaneIDs()) != 2 {
		t.Fatalf("ownership = %+v", own.CreatedPaneIDs())
	}
	if len(c.Closes) != 1 || c.Closes[0] != "p3" {
		t.Fatalf("closes = %v, want [p3]", c.Closes)
	}
}

func TestEnableReadyTimeoutClosesCandidate(t *testing.T) {
	cfg := mustLoad(t, `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
[[agents]]
id = "codex-deepseek"
kind = "codex"
timeout = "1s"
[[agents]]
id = "pi"
kind = "pi"
`)
	c := scriptedClient()
	a := New(c, baseEnv(), cfg)
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: target, PaneID: "p3", LaunchPending: true}, nil
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected ready timeout")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	if len(c.Closes) != 1 || c.Closes[0] != "p3" {
		t.Fatalf("closes = %v", c.Closes)
	}
}

func TestEnableRatioFailureRollsBackCandidate(t *testing.T) {
	a, c := setupApp(t, nil)
	// 2->3 sets a ratio after the split; fail it.
	var splits int
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		splits++
		return &herdr.PaneInfo{PaneID: fmt.Sprintf("p%d", splits)}, nil
	}
	c.RatioFn = func(ctx context.Context, req herdr.SetSplitRatioRequest) error {
		return errors.New("ratio boom")
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected ratio failure")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	own := a.layout.Ownership()
	if len(own.CreatedPaneIDs()) != 2 {
		t.Fatalf("ownership = %v, candidate must be rolled back", own.CreatedPaneIDs())
	}
}

func TestEnableSubscribeFailureRollsBack(t *testing.T) {
	a, c := setupApp(t, nil)
	subscribeCalls := 0
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		subscribeCalls++
		if subscribeCalls >= 1 {
			return nil, errors.New("subscribe boom")
		}
		return herdrmock.NewSubscription(), nil
	}
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected subscribe failure")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	own := a.layout.Ownership()
	if len(own.CreatedPaneIDs()) != 2 {
		t.Fatalf("ownership = %v", own.CreatedPaneIDs())
	}
}

func TestDisableShrinksActiveSet(t *testing.T) {
	a, _ := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}
	// Close claude (middle of catalog order).
	if err := a.DisableAgent(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}
	if err := a.DisableAgent(context.Background(), "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	if err := a.DisableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex"}) {
		t.Fatalf("active = %v", got)
	}
	// The last active agent cannot be closed.
	if err := a.DisableAgent(context.Background(), "codex"); err == nil {
		t.Fatal("closing the last agent must fail")
	}
}

func TestDisableRemovesFromOwnershipAndIndexes(t *testing.T) {
	a, c := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	pi := a.ActiveAgents()[2]
	if err := a.DisableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if a.layout.Ownership().Owns(pi.PaneID) {
		t.Fatal("closed pane must leave ownership")
	}
	a.mu.Lock()
	_, inPane := a.paneIndex[pi.PaneID]
	_, inName := a.nameIndex[pi.RuntimeName]
	a.mu.Unlock()
	if inPane || inName {
		t.Fatal("closed instance must leave the event indexes")
	}
	// Close calls include the pi pane.
	found := false
	for _, id := range c.Closes {
		if id == pi.PaneID {
			found = true
		}
	}
	if !found {
		t.Fatalf("pi pane never closed: %v", c.Closes)
	}
}

func TestDisablePrepareSwapFailureKeepsSet(t *testing.T) {
	a, c := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	before := activeIDs(a)
	c.SwapFn = func(ctx context.Context, a2, b string) (*herdr.SwapResult, error) {
		return nil, errors.New("swap boom")
	}
	if err := a.DisableAgent(context.Background(), "codex"); err == nil {
		t.Fatal("expected swap failure")
	}
	if !reflect.DeepEqual(activeIDs(a), before) {
		t.Fatalf("active = %v, want %v", activeIDs(a), before)
	}
}

func TestDisableCloseFailureKeepsSet(t *testing.T) {
	a, c := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	before := activeIDs(a)
	pi := a.ActiveAgents()[2]
	c.CloseFn = func(ctx context.Context, paneID string) error {
		if paneID == pi.PaneID {
			return errors.New("close boom")
		}
		return nil
	}
	if err := a.DisableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected close failure")
	}
	if !reflect.DeepEqual(activeIDs(a), before) {
		t.Fatalf("active = %v, want %v", activeIDs(a), before)
	}
	// pi must still be owned and in the targets.
	if !a.layout.Ownership().Owns(pi.PaneID) {
		t.Fatal("target must stay owned when close failed")
	}
}

func TestDisableCanonicalizeFailureDegraded(t *testing.T) {
	a, c := setupApp(t, nil)
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	pi := a.ActiveAgents()[2]
	// Fail the canonicalize step after the close succeeds: the close of the
	// pi pane succeeds, but a subsequent swap (used by canonicalize) fails.
	var closeCount int
	c.CloseFn = func(ctx context.Context, paneID string) error {
		if paneID == pi.PaneID {
			closeCount++
			return nil
		}
		return nil
	}
	// The fake layout's reading order is already canonical, so canonicalize
	// performs no swaps; simulate a post-close failure via the ratio step
	// (called after canonicalize).
	c.RatioFn = func(ctx context.Context, req herdr.SetSplitRatioRequest) error {
		if closeCount > 0 {
			return errors.New("ratio boom after close")
		}
		return nil
	}
	err := a.DisableAgent(context.Background(), "pi")
	if err == nil {
		t.Fatal("expected degraded error")
	}
	// pi must be gone from the active set and the broadcast targets.
	if got := activeIDs(a); reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("pi must be removed after a successful close: %v", got)
	}
	// Next broadcast excludes the closed runtime.
	if _, err := a.Submit("post"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-a.Results():
		if len(r.Results) != 2 {
			t.Fatalf("results = %d, want 2 (pi removed)", len(r.Results))
		}
		for _, tr := range r.Results {
			if tr.AgentID == "pi" {
				t.Fatalf("closed runtime still targeted: %+v", r.Results)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no broadcast result")
	}
}

func TestShutdownDuringEnableCleansCandidate(t *testing.T) {
	c := scriptedClient()
	startGate := make(chan struct{})
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.PaneID == "p3" {
			select {
			case <-startGate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	a := New(c, baseEnv(), mustLoad(t, fixture4))
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}

	enabled := make(chan error, 1)
	go func() { enabled <- a.EnableAgent(context.Background(), "pi") }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if len(c.StartCalls()) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("candidate start never happened")
		}
		time.Sleep(5 * time.Millisecond)
	}

	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- a.Shutdown() }()

	select {
	case err := <-enabled:
		if err == nil {
			t.Fatal("enable must fail during shutdown")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("enable did not abort")
	}
	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked on mutation")
	}
	close(startGate)
	// All owned panes closed (candidate + actives).
	closed := map[string]bool{}
	for _, id := range c.Closes {
		closed[id] = true
	}
	for _, id := range []string{"p1", "p2", "p3"} {
		if !closed[id] {
			t.Fatalf("pane %s not closed: %v", id, c.Closes)
		}
	}
}

func TestConcurrentEnableSerialized(t *testing.T) {
	a, c := setupApp(t, nil)
	startGate := make(chan struct{})
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.PaneID == "p3" {
			<-startGate
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	errs := make(chan error, 2)
	go func() { errs <- a.EnableAgent(context.Background(), "codex-deepseek") }()
	go func() { errs <- a.EnableAgent(context.Background(), "pi") }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if len(c.StartCalls()) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no enable started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(startGate)
	for i := 0; i < 2; i++ {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatalf("enable error: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("enable never completed")
		}
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}
}

func TestMutationAndSubmitNoMixedTargets(t *testing.T) {
	a, _ := setupApp(t, nil)
	// Submit before, during, and after an enable; each batch must see a
	// consistent target set.
	if _, err := a.Submit("before"); err != nil {
		t.Fatal(err)
	}
	r := waitResult(t, a.Results())
	if len(r.Results) != 2 {
		t.Fatalf("before results = %d", len(r.Results))
	}
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Submit("after"); err != nil {
		t.Fatal(err)
	}
	r = waitResult(t, a.Results())
	if len(r.Results) != 3 {
		t.Fatalf("after results = %d, want 3", len(r.Results))
	}
}

func TestStaleEventsIgnoredAfterReenable(t *testing.T) {
	c := scriptedClient()
	sub := herdrmock.NewSubscription()
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		return sub, nil
	}
	a := New(c, baseEnv(), mustLoad(t, fixture4))
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()

	old := a.ActiveAgents()[0] // codex, generation 1
	if err := a.DisableAgent(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	if err := a.EnableAgent(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	new := a.ActiveAgents()[0]
	if new.Generation != 2 {
		t.Fatalf("generation = %d, want 2", new.Generation)
	}

	// Force a known status on the new instance.
	a.mu.Lock()
	cur, _ := a.active.ByID("codex")
	cur.Status = domain.StatusIdle
	a.active.UpdateInstance(cur)
	a.mu.Unlock()

	// Delayed events from the old pane/generation must be ignored.
	sub.Emit(herdr.Event{Event: "pane_agent_status_changed", Data: rawJSON(t, map[string]any{
		"pane_id": old.PaneID, "agent_status": "blocked",
	})})
	sub.Emit(herdr.Event{Event: "pane_closed", Data: rawJSON(t, map[string]any{"pane_id": old.PaneID})})
	time.Sleep(150 * time.Millisecond)
	cur, _ = a.active.ByID("codex")
	if cur.Status != domain.StatusIdle {
		t.Fatalf("stale event overwrote status: %q", cur.Status)
	}
}

func TestCandidateEventsDoNotTouchActiveSet(t *testing.T) {
	c := scriptedClient()
	sub := herdrmock.NewSubscription()
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		return sub, nil
	}
	startGate := make(chan struct{})
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.PaneID == "p3" {
			select {
			case <-startGate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	a := New(c, baseEnv(), mustLoad(t, fixture4))
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()

	enabled := make(chan error, 1)
	go func() { enabled <- a.EnableAgent(context.Background(), "pi") }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if len(c.StartCalls()) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("candidate start never happened")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Candidate status event while enabling: the candidate is not in the
	// active set, and its events must not update anything before commit.
	sub.Emit(herdr.Event{Event: "pane_agent_status_changed", Data: rawJSON(t, map[string]any{
		"pane_id": "p3", "agent_status": "working",
	})})
	time.Sleep(100 * time.Millisecond)
	if st, ok := a.active.ByID("pi"); ok {
		t.Fatalf("candidate must not appear in the active set before commit: %+v", st)
	}
	close(startGate)
	select {
	case err := <-enabled:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("enable did not complete")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("active = %v", got)
	}
}

func TestStatusEventsUpdateActiveAgents(t *testing.T) {
	c := scriptedClient()
	sub := herdrmock.NewSubscription()
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		return sub, nil
	}
	a := New(c, baseEnv(), mustLoad(t, fixture4))
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()

	updates := make(chan domain.AgentStatusUpdate, 8)
	a.SetStatusCallback(func(u domain.AgentStatusUpdate) { updates <- u })

	codex := a.ActiveAgents()[0]
	sub.Emit(herdr.Event{Event: "pane_agent_status_changed", Data: rawJSON(t, map[string]any{
		"pane_id": codex.PaneID, "agent_status": "working",
	})})
	select {
	case u := <-updates:
		if u.AgentID != "codex" || u.Status != domain.StatusWorking {
			t.Fatalf("update = %+v", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no status update")
	}
	// Unrelated pane events are ignored.
	sub.Emit(herdr.Event{Event: "pane_agent_status_changed", Data: rawJSON(t, map[string]any{
		"pane_id": "w1:p99", "agent_status": "blocked",
	})})
	select {
	case u := <-updates:
		t.Fatalf("unrelated event must be ignored, got %+v", u)
	case <-time.After(150 * time.Millisecond):
	}
}

func rawJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitResult(t *testing.T, results <-chan domain.BroadcastResult) domain.BroadcastResult {
	t.Helper()
	select {
	case r := <-results:
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for broadcast result")
		return domain.BroadcastResult{}
	}
}

var _ = strings.Contains
