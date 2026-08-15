// Package preflight validates the launch environment and the Herdr
// single-pane precondition before any mutation.
package preflight

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/kowloonzh/agenthub/internal/herdr"
)

// Env is the raw process environment AgentHub was launched with.
type Env struct {
	HerdrEnv    string
	SocketPath  string
	WorkspaceID string
	TabID       string
	PaneID      string
	CWD         string
}

// Result is the validated launch context.
type Result struct {
	CWD          string
	SourcePaneID string
	Layout       *herdr.Layout
	TabHeight    int
}

// ErrNotInHerdr means AgentHub was launched outside a Herdr-managed pane.
var ErrNotInHerdr = errors.New("agenthub must run inside a Herdr pane (HERDR_ENV=1)")

// ErrNotSinglePane means the current tab has more than one pane.
var ErrNotSinglePane = errors.New("agenthub must run inside a single-pane Herdr tab")

// Check validates the environment and the single-pane precondition using only
// read operations. It returns a descriptive error without mutating anything.
func Check(ctx context.Context, client herdr.Client, env Env) (*Result, error) {
	if env.HerdrEnv != "1" {
		return nil, ErrNotInHerdr
	}
	switch {
	case env.SocketPath == "":
		return nil, errors.New("HERDR_SOCKET_PATH is empty")
	case env.WorkspaceID == "":
		return nil, errors.New("HERDR_WORKSPACE_ID is empty")
	case env.TabID == "":
		return nil, errors.New("HERDR_TAB_ID is empty")
	case env.PaneID == "":
		return nil, errors.New("HERDR_PANE_ID is empty")
	}

	absCWD, err := filepath.Abs(env.CWD)
	if err != nil {
		return nil, fmt.Errorf("resolve working directory: %w", err)
	}

	snap, err := client.Snapshot(ctx)
	if err != nil {
		return nil, fmt.Errorf("herdr snapshot: %w", err)
	}
	if snap == nil {
		return nil, errors.New("herdr snapshot is empty")
	}

	if !hasWorkspace(snap, env.WorkspaceID) {
		return nil, fmt.Errorf("workspace %q not found in snapshot", env.WorkspaceID)
	}
	if !hasTab(snap, env.TabID) {
		return nil, fmt.Errorf("tab %q not found in snapshot", env.TabID)
	}

	lay := snap.LayoutFor(env.TabID)
	if lay == nil {
		return nil, fmt.Errorf("no layout for tab %q", env.TabID)
	}
	if lay.PaneCount() != 1 {
		return nil, fmt.Errorf("%w: tab %q has %d panes", ErrNotSinglePane, env.TabID, lay.PaneCount())
	}
	if len(lay.Panes) == 0 || lay.Panes[0].PaneID != env.PaneID {
		got := ""
		if len(lay.Panes) > 0 {
			got = lay.Panes[0].PaneID
		}
		return nil, fmt.Errorf("single pane %q does not match HERDR_PANE_ID %q", got, env.PaneID)
	}

	return &Result{
		CWD:          absCWD,
		SourcePaneID: env.PaneID,
		Layout:       lay,
		TabHeight:    lay.Area.Height,
	}, nil
}

func hasWorkspace(s *herdr.Snapshot, id string) bool {
	for _, w := range s.Workspaces {
		if w.WorkspaceID == id {
			return true
		}
	}
	return false
}

func hasTab(s *herdr.Snapshot, id string) bool {
	for _, t := range s.Tabs {
		if t.TabID == id {
			return true
		}
	}
	return false
}
