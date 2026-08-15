// Package domain holds the core data types and invariants shared across the
// AgentHub v1 process. It has no dependency on the Herdr socket transport.
package domain

import (
	"fmt"
	"strings"
	"time"
)

// AppState is the serialized application state machine (see technical design
// section 11).
type AppState string

const (
	StatePreflight      AppState = "preflight"
	StateLayoutCreating AppState = "layout_creating"
	StateAgentsStarting AppState = "agents_starting"
	StateReady          AppState = "ready"
	StateBroadcasting   AppState = "broadcasting"
	StateClosing        AppState = "closing"
	StateExited         AppState = "exited"
	StateError          AppState = "error"
)

// AgentKind is the fixed set of agents AgentHub v1 can launch.
type AgentKind string

const (
	KindCodex  AgentKind = "codex"
	KindClaude AgentKind = "claude"
)

func (k AgentKind) Valid() bool {
	return k == KindCodex || k == KindClaude
}

func (k AgentKind) String() string { return string(k) }

// AgentStatus mirrors Herdr's agent_status enum. v1 adds Unavailable for
// agents whose pane exited or closed.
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

// PaneOwnership records the authoritative pane IDs created by this run.
// Cleanup may only ever touch CodexPaneID and ClaudePaneID.
type PaneOwnership struct {
	SourcePaneID string
	CodexPaneID  string
	ClaudePaneID string
}

// CreatedPaneIDs returns the non-empty pane IDs this run created, in the fixed
// shutdown order (Claude first, then Codex).
func (o PaneOwnership) CreatedPaneIDs() []string {
	var out []string
	if o.ClaudePaneID != "" {
		out = append(out, o.ClaudePaneID)
	}
	if o.CodexPaneID != "" {
		out = append(out, o.CodexPaneID)
	}
	return out
}

// Owns reports whether id is one of the panes created by this run.
func (o PaneOwnership) Owns(id string) bool {
	return id != "" && (id == o.CodexPaneID || id == o.ClaudePaneID)
}

// AgentSpec describes a single agent to launch.
type AgentSpec struct {
	Name    string
	Kind    AgentKind
	PaneID  string
	CWD     string
	Timeout time.Duration
}

// Broadcast is one queued user message.
type Broadcast struct {
	Sequence    uint64
	Text        string
	SubmittedAt time.Time
}

// TargetResult is the outcome of submitting one broadcast to one agent.
type TargetResult struct {
	Target   string
	OK       bool
	ErrCode  string
	ErrMsg   string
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
