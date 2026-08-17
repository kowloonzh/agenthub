package run

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
	"github.com/kowloonzh/agenthub/internal/preflight"
	"github.com/kowloonzh/agenthub/internal/tui"
)

func mustFixtureConfig(t *testing.T) *config.Config {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/config.toml"
	content := `version = 1
initial_agents = ["codex", "claude"]

[[agents]]
id = "codex"
kind = "codex"

[[agents]]
id = "claude"
kind = "claude"

[[agents]]
id = "codex-deepseek"
kind = "codex"
args = ["--profile", "deepseek"]

[[agents]]
id = "pi"
kind = "pi"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func setupApp(t *testing.T) (*app.App, *herdrmock.Client) {
	t.Helper()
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
	c.SwapFn = func(ctx context.Context, s, d string) (*herdr.SwapResult, error) {
		return &herdr.SwapResult{Changed: true}, nil
	}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name, PaneID: req.PaneID, LaunchPending: true}, nil
	}
	c.GetAgentFn = func(ctx context.Context, target string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: target, InteractiveReady: true}, nil
	}
	c.SubscribeFn = func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
		return herdrmock.NewSubscription(), nil
	}
	c.PromptFn = func(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{}, nil
	}

	a := app.New(c, preflight.Env{
		HerdrEnv:    "1",
		SocketPath:  "/tmp/s",
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/tmp",
	}, mustFixtureConfig(t))
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown() })
	return a, c
}

func bridgeModel(a *app.App) appModel {
	return appModel{inner: tui.New(domain.StateReady, a.Catalog(), a.ActiveAgents()), app: a}
}

func TestAppModelSubmitBridges(t *testing.T) {
	a, c := setupApp(t)
	m := bridgeModel(a)

	nm, cmd := m.Update(tui.SubmitMsg{Text: "hi"})
	_ = nm
	if cmd == nil {
		t.Fatal("expected command")
	}
	msg := cmd()
	if _, ok := msg.(tui.StateMsg); !ok {
		t.Fatalf("expected StateMsg, got %T", msg)
	}

	select {
	case r := <-a.Results():
		if len(r.Results) != 2 {
			t.Fatalf("results = %d, want 2", len(r.Results))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for broadcast")
	}
	if got := len(c.PromptCalls()); got != 2 {
		t.Fatalf("prompt calls = %d, want 2", got)
	}
}

func TestAppModelQuitShutsDown(t *testing.T) {
	a, c := setupApp(t)
	m := bridgeModel(a)

	_, cmd := m.Update(tui.QuitMsg{})
	if cmd == nil {
		t.Fatal("expected command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("expected tea.QuitMsg, got %T", msg)
	}
	if a.State() != domain.StateExited {
		t.Fatalf("state = %q, want exited", a.State())
	}
	if got := len(c.Closes); got != 2 {
		t.Fatalf("closes = %d, want 2", got)
	}
}

func TestAppModelEnableBridges(t *testing.T) {
	a, c := setupApp(t)
	m := bridgeModel(a)

	nm, cmd := m.Update(tui.EnableAgentMsg{AgentID: "codex-deepseek"})
	if cmd == nil {
		t.Fatal("expected command")
	}
	if nm.(appModel).inner.State() != domain.StateUpdatingAgents {
		t.Fatalf("state = %q, want updating_agents", nm.(appModel).inner.State())
	}
	msg := cmd()
	res, ok := msg.(tui.MutationResultMsg)
	if !ok {
		t.Fatalf("expected MutationResultMsg, got %T", msg)
	}
	if !res.OK || res.Err != nil {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Active) != 3 {
		t.Fatalf("active = %d, want 3", len(res.Active))
	}
	// The new agent carried the exact profile args.
	found := false
	for _, s := range c.StartCalls() {
		if len(s.Args) == 2 && s.Args[0] == "--profile" && s.Args[1] == "deepseek" {
			found = true
		}
	}
	if !found {
		t.Fatalf("codex-deepseek start args not found: %+v", c.StartCalls())
	}
}

func TestAppModelDisableBridges(t *testing.T) {
	a, _ := setupApp(t)
	if err := a.EnableAgent(context.Background(), "pi"); err != nil {
		t.Fatal(err)
	}
	m := bridgeModel(a)

	_, cmd := m.Update(tui.DisableAgentMsg{AgentID: "pi"})
	if cmd == nil {
		t.Fatal("expected command")
	}
	msg := cmd()
	res, ok := msg.(tui.MutationResultMsg)
	if !ok {
		t.Fatalf("expected MutationResultMsg, got %T", msg)
	}
	if !res.OK || len(res.Active) != 2 {
		t.Fatalf("result = %+v", res)
	}
	for _, aa := range res.Active {
		if aa.Definition.ID == "pi" {
			t.Fatal("pi must not be in the active set after disable")
		}
	}
}

func TestAppModelMouseClickCardBridges(t *testing.T) {
	a, _ := setupApp(t)
	m := bridgeModel(a)
	nm0, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 8})
	m = nm0.(appModel)

	// Click the codex-deepseek card (third card, inactive).
	hits := m.inner.CardHitboxes()
	var deepX int
	for _, h := range hits {
		if h.AgentID == "codex-deepseek" {
			deepX = h.X
		}
	}
	nm, cmd := m.Update(tea.MouseClickMsg{X: deepX, Y: 0, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("card click must produce a command")
	}
	msg := cmd()
	if _, ok := msg.(tui.EnableAgentMsg); !ok {
		t.Fatalf("expected EnableAgentMsg, got %T", msg)
	}
	_ = nm
}

func TestAppModelViewUsesAltScreenAndCellMotion(t *testing.T) {
	a, _ := setupApp(t)
	m := bridgeModel(a)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 8})
	m = nm.(appModel)
	v := m.View()
	if !v.AltScreen {
		t.Fatal("bridged View must enable the Alt Screen")
	}
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode = %v, want cell motion", v.MouseMode)
	}
}
