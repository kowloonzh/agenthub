package run

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
	"github.com/kowloonzh/agenthub/internal/preflight"
	"github.com/kowloonzh/agenthub/internal/tui"
)

func setupApp(t *testing.T) (*app.App, *herdrmock.Client) {
	t.Helper()
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return &herdr.Snapshot{
			Version:  "0.8.0",
			Protocol: 19,
			Workspaces: []herdr.WorkspaceInfo{{WorkspaceID: "w1"}},
			Tabs:       []herdr.TabInfo{{TabID: "w1:t1", WorkspaceID: "w1"}},
			Layouts: []herdr.Layout{{
				WorkspaceID: "w1", TabID: "w1:t1", Area: herdr.Rect{Height: 61},
				Panes: []herdr.LayoutPane{{PaneID: "w1:p1"}},
			}},
		}, nil
	}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		if req.Direction == herdr.SplitDown {
			return &herdr.PaneInfo{PaneID: "p1"}, nil
		}
		return &herdr.PaneInfo{PaneID: "p2"}, nil
	}
	c.SwapFn = func(ctx context.Context, s, d string) (*herdr.SwapResult, error) {
		return &herdr.SwapResult{Changed: true}, nil
	}
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		return &herdr.AgentInfo{Name: req.Name}, nil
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
	})
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown() })
	return a, c
}

func TestAppModelSubmitBridges(t *testing.T) {
	a, c := setupApp(t)
	m := appModel{inner: tui.New(domain.StateReady), app: a}

	nm, cmd := m.Update(tui.SubmitMsg{Text: "hi"})
	_ = nm
	if cmd == nil {
		t.Fatal("expected command")
	}
	msg := cmd()
	if _, ok := msg.(tui.StateMsg); !ok {
		t.Fatalf("expected StateMsg, got %T", msg)
	}

	// Wait for the async broadcast to reach both targets.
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
	m := appModel{inner: tui.New(domain.StateReady), app: a}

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
