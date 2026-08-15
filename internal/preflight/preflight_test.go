package preflight

import (
	"context"
	"errors"
	"testing"

	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func baseEnv() Env {
	return Env{
		HerdrEnv:    "1",
		SocketPath:  "/tmp/herdr.sock",
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/home/u/proj",
	}
}

func singlePaneSnap() *herdr.Snapshot {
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
	}
}

func TestRejectsOutsideHerdrWithoutWrites(t *testing.T) {
	c := &herdrmock.Client{}
	env := baseEnv()
	env.HerdrEnv = "0"

	_, err := Check(context.Background(), c, env)
	if !errors.Is(err, ErrNotInHerdr) {
		t.Fatalf("err = %v, want ErrNotInHerdr", err)
	}
	if got := c.Calls(); len(got) != 0 {
		t.Fatalf("expected no client calls, got %v", got)
	}
}

func TestRejectsMultiPaneWithoutWrites(t *testing.T) {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		s := singlePaneSnap()
		s.Layouts[0].Panes = append(s.Layouts[0].Panes, herdr.LayoutPane{PaneID: "w1:p2"})
		return s, nil
	}

	_, err := Check(context.Background(), c, baseEnv())
	if !errors.Is(err, ErrNotSinglePane) {
		t.Fatalf("err = %v, want ErrNotSinglePane", err)
	}
	if got := c.Calls(); len(got) != 1 || got[0] != "snapshot" {
		t.Fatalf("calls = %v, want [snapshot]", got)
	}
}

func TestRejectsPaneMismatch(t *testing.T) {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return singlePaneSnap(), nil
	}

	env := baseEnv()
	env.PaneID = "w1:other"
	_, err := Check(context.Background(), c, env)
	if err == nil {
		t.Fatal("expected error for pane mismatch")
	}
}

func TestRejectsMissingTab(t *testing.T) {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return singlePaneSnap(), nil
	}
	env := baseEnv()
	env.TabID = "w1:t9"
	_, err := Check(context.Background(), c, env)
	if err == nil {
		t.Fatal("expected error for missing tab")
	}
}

func TestSuccessReturnsValidatedContext(t *testing.T) {
	c := &herdrmock.Client{}
	c.SnapshotFn = func(ctx context.Context) (*herdr.Snapshot, error) {
		return singlePaneSnap(), nil
	}

	res, err := Check(context.Background(), c, baseEnv())
	if err != nil {
		t.Fatal(err)
	}
	if res.SourcePaneID != "w1:p1" {
		t.Fatalf("source pane = %q", res.SourcePaneID)
	}
	if res.CWD != "/home/u/proj" {
		t.Fatalf("cwd = %q", res.CWD)
	}
	if res.TabHeight != 61 {
		t.Fatalf("tab height = %d", res.TabHeight)
	}
	if res.Layout == nil {
		t.Fatal("layout should be set")
	}
}
