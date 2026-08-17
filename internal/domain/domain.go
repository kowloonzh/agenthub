// Package domain holds the core data types and invariants shared across the
// AgentHub v2 process. It has no dependency on the Herdr socket transport.
package domain

import (
	"fmt"
	"strings"
	"time"
)

// AppState is the serialized application state machine.
type AppState string

const (
	StatePreflight      AppState = "preflight"
	StateLayoutCreating AppState = "layout_creating"
	StateAgentsStarting AppState = "agents_starting"
	StateReady          AppState = "ready"
	StateBroadcasting   AppState = "broadcasting"
	StateUpdatingAgents AppState = "updating_agents"
	StateClosing        AppState = "closing"
	StateExited         AppState = "exited"
	StateError          AppState = "error"
)

// KindCodex and KindClaude are the builtin default kinds. They are plain
// strings: any Herdr-supported kind is allowed, and the same kind can back
// multiple Definitions with different IDs and args.
const (
	KindCodex  = "codex"
	KindClaude = "claude"
)

// AgentStatus mirrors Herdr's agent_status enum plus Unavailable for panes
// that exited or closed.
type AgentStatus string

const (
	StatusIdle        AgentStatus = "idle"
	StatusWorking     AgentStatus = "working"
	StatusBlocked     AgentStatus = "blocked"
	StatusDone        AgentStatus = "done"
	StatusUnknown     AgentStatus = "unknown"
	StatusUnavailable AgentStatus = "unavailable"
)

// RunContext is the launch context inherited from the Herdr pane environment.
type RunContext struct {
	SocketPath  string
	WorkspaceID string
	TabID       string
	PaneID      string
	CWD         string
}

// Validate checks the environment-derived identifiers needed to start. It
// reports which requirement failed.
func (c RunContext) Validate() error {
	switch {
	case c.SocketPath == "":
		return fmt.Errorf("HERDR_SOCKET_PATH is empty")
	case c.WorkspaceID == "":
		return fmt.Errorf("HERDR_WORKSPACE_ID is empty")
	case c.TabID == "":
		return fmt.Errorf("HERDR_TAB_ID is empty")
	case c.PaneID == "":
		return fmt.Errorf("HERDR_PANE_ID is empty")
	case c.CWD == "":
		return fmt.Errorf("working directory is empty")
	}
	return nil
}

// PaneOwnership is the authoritative, ordered set of pane IDs created by this
// run. Cleanup may only ever close panes listed here, in reverse creation
// order; the source pane is never added.
type PaneOwnership struct {
	SourcePaneID string
	OwnedPaneIDs []string
}

// Add records a newly created pane. Duplicates are rejected.
func (o *PaneOwnership) Add(id string) error {
	if id == "" {
		return fmt.Errorf("cannot own an empty pane id")
	}
	for _, existing := range o.OwnedPaneIDs {
		if existing == id {
			return fmt.Errorf("pane %s already owned", id)
		}
	}
	o.OwnedPaneIDs = append(o.OwnedPaneIDs, id)
	return nil
}

// Remove forgets a pane that has been closed. It is a no-op for unknown ids.
func (o *PaneOwnership) Remove(id string) {
	for i, existing := range o.OwnedPaneIDs {
		if existing == id {
			o.OwnedPaneIDs = append(o.OwnedPaneIDs[:i], o.OwnedPaneIDs[i+1:]...)
			return
		}
	}
}

// Owns reports whether id is one of the panes created by this run.
func (o PaneOwnership) Owns(id string) bool {
	if id == "" {
		return false
	}
	for _, existing := range o.OwnedPaneIDs {
		if existing == id {
			return true
		}
	}
	return false
}

// CreatedPaneIDs returns a copy of the owned pane IDs in creation order.
// Shutdown closes them in reverse order.
func (o PaneOwnership) CreatedPaneIDs() []string {
	return append([]string(nil), o.OwnedPaneIDs...)
}

// Clone returns an independent copy.
func (o PaneOwnership) Clone() PaneOwnership {
	return PaneOwnership{
		SourcePaneID: o.SourcePaneID,
		OwnedPaneIDs: o.CreatedPaneIDs(),
	}
}

// ActiveAgent is one currently running agent instance. Identity is carried by
// Definition.ID, PaneID, RuntimeName, and Generation; there is no fixed slot
// or spatial position in the identity.
type ActiveAgent struct {
	Definition  AgentDefinition
	RuntimeName string
	PaneID      string
	Status      AgentStatus
	Generation  uint64
}

// AgentStatusUpdate is an agent-status change published to the TUI.
type AgentStatusUpdate struct {
	AgentID    string
	Generation uint64
	Status     AgentStatus
}

// Broadcast is one queued user message.
type Broadcast struct {
	Sequence    uint64
	Text        string
	SubmittedAt time.Time
}

// TargetResult is the outcome of submitting one broadcast to one agent.
// AgentID and RuntimeName identify the target without any slot or name-suffix
// parsing.
type TargetResult struct {
	AgentID     string
	RuntimeName string
	OK          bool
	ErrCode     string
	ErrMsg      string
}

// BroadcastResult is the aggregate outcome of one broadcast across all agents.
type BroadcastResult struct {
	Sequence uint64
	Results  []TargetResult
}

// HasFailure reports whether any target failed to accept the prompt.
func (b BroadcastResult) HasFailure() bool {
	for _, r := range b.Results {
		if !r.OK {
			return true
		}
	}
	return false
}

// ErrorCode returns a stable short code for a structured error message.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}
