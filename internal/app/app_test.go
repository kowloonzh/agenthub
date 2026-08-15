package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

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

func happyClient() *herdrmock.Client {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return &herdr.Snapshot{
			Version:  "0.8.0",
			Protocol: 19,
			Workspaces: []herdr.WorkspaceInfo{
				{WorkspaceID: "w1"},
			},
			Tabs: []herdr.TabInfo{
				{TabID: "w1:t1", WorkspaceID: "w1"},
			},
			Layouts: []herdr.Layout{
				{
					WorkspaceID: "w1",
					TabID:       "w1:t1",
					Area:        herdr.Rect{Height: 61},
					Panes:       []herdr.LayoutPane{{PaneID: "w1:p1"}},
				},
			},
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
	return c
}

func TestHappyPathSetupAndShutdown(t *testing.T) {
	c := happyClient()
	a := New(c, baseEnv())

	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.State() != domain.StateReady {
		t.Fatalf("state = %q, want ready", a.State())
	}
	own := a.Ownership()
	if own.SourcePaneID != "w1:p1" || own.CodexPaneID != "p1" || own.ClaudePaneID != "p2" {
		t.Fatalf("ownership = %+v", own)
	}

	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	want := []string{"p2", "p1"} // Claude then Codex
	got := c.Closes
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("closes = %v, want %v", got, want)
	}
	if a.State() != domain.StateExited {
		t.Fatalf("state = %q, want exited", a.State())
	}
}

func TestPreflightFailureNoCleanupWrites(t *testing.T) {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		s := &herdr.Snapshot{
			Version:  "0.8.0",
			Protocol: 19,
			Workspaces: []herdr.WorkspaceInfo{{WorkspaceID: "w1"}},
			Tabs:       []herdr.TabInfo{{TabID: "w1:t1", WorkspaceID: "w1"}},
			Layouts: []herdr.Layout{{
				WorkspaceID: "w1", TabID: "w1:t1",
				Panes: []herdr.LayoutPane{{PaneID: "w1:p1"}, {PaneID: "w1:p2"}},
			}},
		}
		return s, nil
	}

	a := New(c, baseEnv())
	err := a.Setup(context.Background())
	if err == nil {
		t.Fatal("expected preflight error")
	}
	if len(c.Closes) != 0 {
		t.Fatalf("no cleanup writes expected, got %v", c.Closes)
	}
	if a.State() != domain.StateError {
		t.Fatalf("state = %q, want error", a.State())
	}
}

func TestAgentStartFailureRollsBackBothPanes(t *testing.T) {
	c := happyClient()
	c.StartFn = func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
		if req.Kind == "claude" {
			return nil, errors.New("claude boom")
		}
		return &herdr.AgentInfo{Name: req.Name}, nil
	}

	a := New(c, baseEnv())
	if err := a.Setup(context.Background()); err == nil {
		t.Fatal("expected agent start error")
	}
	want := []string{"p2", "p1"}
	got := c.Closes
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("closes = %v, want %v", got, want)
	}
}

func TestShutdownIsIdempotent(t *testing.T) {
	c := happyClient()
	a := New(c, baseEnv())
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if len(c.Closes) != 2 {
		t.Fatalf("closes = %v, want exactly 2 (idempotent)", c.Closes)
	}
}

func TestSubmitBroadcastsToBothTargets(t *testing.T) {
	c := happyClient()
	a := New(c, baseEnv())
	if err := a.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()

	if _, err := a.Submit("hello"); err != nil {
		t.Fatal(err)
	}

	select {
	case r := <-a.Results():
		if len(r.Results) != 2 {
			t.Fatalf("results = %d, want 2", len(r.Results))
		}
		for _, tr := range r.Results {
			if !tr.OK {
				t.Fatalf("target %q failed: %v", tr.Target, tr.ErrMsg)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for broadcast result")
	}
}

func TestSubmitBeforeSetupFails(t *testing.T) {
	c := happyClient()
	a := New(c, baseEnv())
	if _, err := a.Submit("hi"); err == nil {
		t.Fatal("expected error submitting before setup")
	}
}
