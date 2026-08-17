// Package herdr defines the AgentHub view of the Herdr socket API: the wire
// types, the Client interface the business layer depends on, and structured
// errors. The concrete transport lives in this package too (transport.go).
package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// AgentStatus mirrors Herdr's agent_status enum.
type AgentStatus string

const (
	AgentIdle    AgentStatus = "idle"
	AgentWorking AgentStatus = "working"
	AgentBlocked AgentStatus = "blocked"
	AgentDone    AgentStatus = "done"
	AgentUnknown AgentStatus = "unknown"
)

// SplitDirection is the direction for pane.split.
type SplitDirection string

const (
	SplitRight SplitDirection = "right"
	SplitDown  SplitDirection = "down"
)

// PaneDirection is a directional move for focus/swap.
type PaneDirection string

const (
	DirLeft  PaneDirection = "left"
	DirRight PaneDirection = "right"
	DirUp    PaneDirection = "up"
	DirDown  PaneDirection = "down"
)

// WorkspaceInfo is a subset of the Herdr workspace object.
type WorkspaceInfo struct {
	WorkspaceID string `json:"workspace_id"`
	Number      int    `json:"number"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	PaneCount   int    `json:"pane_count"`
	TabCount    int    `json:"tab_count"`
	ActiveTabID string `json:"active_tab_id"`
	AgentStatus string `json:"agent_status"`
}

// TabInfo is a subset of the Herdr tab object.
type TabInfo struct {
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Number      int    `json:"number"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	PaneCount   int    `json:"pane_count"`
	AgentStatus string `json:"agent_status"`
}

// PaneInfo is a subset of the Herdr pane object.
type PaneInfo struct {
	PaneID                string      `json:"pane_id"`
	TerminalID            string      `json:"terminal_id"`
	WorkspaceID           string      `json:"workspace_id"`
	TabID                 string      `json:"tab_id"`
	Focused               bool        `json:"focused"`
	CWD                   string      `json:"cwd"`
	ForegroundCWD         string      `json:"foreground_cwd"`
	Agent                 string      `json:"agent"`
	TerminalTitle         string      `json:"terminal_title"`
	TerminalTitleStripped string      `json:"terminal_title_stripped"`
	AgentStatus           AgentStatus `json:"agent_status"`
	Revision              uint64      `json:"revision"`
	Label                 string      `json:"label"`
	DisplayAgent          string      `json:"display_agent"`
	Title                 string      `json:"title"`
}

// AgentInfo is a subset of the Herdr agent object.
type AgentInfo struct {
	TerminalID            string      `json:"terminal_id"`
	AgentStatus           AgentStatus `json:"agent_status"`
	WorkspaceID           string      `json:"workspace_id"`
	TabID                 string      `json:"tab_id"`
	PaneID                string      `json:"pane_id"`
	Focused               bool        `json:"focused"`
	Revision              uint64      `json:"revision"`
	Name                  string      `json:"name"`
	Agent                 string      `json:"agent"`
	CWD                   string      `json:"cwd"`
	ForegroundCWD         string      `json:"foreground_cwd"`
	DisplayAgent          string      `json:"display_agent"`
	InteractiveReady      bool        `json:"interactive_ready"`
	LaunchPending         bool        `json:"launch_pending"`
	StateChangeSeq        uint64      `json:"state_change_seq"`
	TerminalTitle         string      `json:"terminal_title"`
	TerminalTitleStripped string      `json:"terminal_title_stripped"`
	Title                 string      `json:"title"`
}

// Rect is a pane/split bounding rectangle in cells.
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// LayoutPane is one pane in a layout snapshot.
type LayoutPane struct {
	PaneID  string `json:"pane_id"`
	Focused bool   `json:"focused"`
	Rect    Rect   `json:"rect"`
}

// LayoutSplit is one split in a layout snapshot.
type LayoutSplit struct {
	ID        string         `json:"id"`
	Direction SplitDirection `json:"direction"`
	Ratio     float64        `json:"ratio"`
	Rect      Rect           `json:"rect"`
}

// Layout is the layout of a single tab.
type Layout struct {
	WorkspaceID   string        `json:"workspace_id"`
	TabID         string        `json:"tab_id"`
	Zoomed        bool          `json:"zoomed"`
	Area          Rect          `json:"area"`
	FocusedPaneID string        `json:"focused_pane_id"`
	Panes         []LayoutPane  `json:"panes"`
	Splits        []LayoutSplit `json:"splits"`
}

// PaneCount returns the number of panes in the layout.
func (l *Layout) PaneCount() int {
	if l == nil {
		return 0
	}
	return len(l.Panes)
}

// Snapshot is the full session snapshot.
type Snapshot struct {
	Version            string          `json:"version"`
	Protocol           int             `json:"protocol"`
	FocusedWorkspaceID string          `json:"focused_workspace_id"`
	FocusedTabID       string          `json:"focused_tab_id"`
	FocusedPaneID      string          `json:"focused_pane_id"`
	Workspaces         []WorkspaceInfo `json:"workspaces"`
	Tabs               []TabInfo       `json:"tabs"`
	Panes              []PaneInfo      `json:"panes"`
	Layouts            []Layout        `json:"layouts"`
	Agents             []AgentInfo     `json:"agents"`
}

// LayoutFor returns the layout for the given tab, or nil.
func (s *Snapshot) LayoutFor(tabID string) *Layout {
	if s == nil {
		return nil
	}
	for i := range s.Layouts {
		if s.Layouts[i].TabID == tabID {
			return &s.Layouts[i]
		}
	}
	return nil
}

// SwapResult is the outcome of pane.swap.
type SwapResult struct {
	Changed       bool    `json:"changed"`
	SourcePaneID  string  `json:"source_pane_id"`
	FocusedPaneID string  `json:"focused_pane_id"`
	TargetPaneID  *string `json:"target_pane_id"`
	Layout        *Layout `json:"layout"`
}

// SplitRequest is a pane.split request.
type SplitRequest struct {
	Direction    SplitDirection `json:"direction"`
	Focus        bool           `json:"focus,omitempty"`
	Ratio        *float64       `json:"ratio,omitempty"`
	TargetPaneID string         `json:"target_pane_id,omitempty"`
	WorkspaceID  string         `json:"workspace_id,omitempty"`
	CWD          string         `json:"cwd,omitempty"`
}

// StartAgentRequest is an agent.start request.
type StartAgentRequest struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	PaneID    string   `json:"pane_id"`
	Args      []string `json:"args,omitempty"`
	TimeoutMS *int64   `json:"timeout_ms,omitempty"`
}

// Subscription selects an event stream on events.subscribe.
type Subscription struct {
	Type   string `json:"type"`
	PaneID string `json:"pane_id,omitempty"`
}

// Event is a subscription event delivered on the subscription connection.
type Event struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// SubscriptionHandle is a live event stream.
type SubscriptionHandle interface {
	// Events returns the channel of subscription events. It is closed when the
	// subscription ends.
	Events() <-chan Event
	// Close terminates the subscription connection.
	Close() error
}

// Error is a structured Herdr error envelope.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Message
}

// Code extracts the Herdr error code from err, if any.
func Code(err error) string {
	var he *Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

// ErrUnknownMethod is returned when a method is not supported by the server.
var ErrUnknownMethod = &Error{Code: "unknown_method", Message: "method not supported by this Herdr version"}

// ErrVersionIncompatible indicates a capability check failed.
var ErrVersionIncompatible = errors.New("herdr version incompatible with agenthub")

// SetSplitRatioRequest addresses a split node by its boolean path from the
// tab root (false = first child, true = second child) and sets its ratio
// (the first child's fraction).
type SetSplitRatioRequest struct {
	Path  []bool
	Ratio float64
}

// Client is the Herdr API surface used by the business layer. The concrete
// socket implementation satisfies it; tests use a fake.
type Client interface {
	Snapshot(ctx context.Context) (*Snapshot, error)
	PaneLayout(ctx context.Context, paneID string) (*Layout, error)
	SplitPane(ctx context.Context, req SplitRequest) (*PaneInfo, error)
	SwapPanes(ctx context.Context, sourcePaneID, targetPaneID string) (*SwapResult, error)
	ClosePane(ctx context.Context, paneID string) error
	FocusPane(ctx context.Context, paneID string) error
	SetSplitRatio(ctx context.Context, req SetSplitRatioRequest) error
	StartAgent(ctx context.Context, req StartAgentRequest) (*AgentInfo, error)
	GetAgent(ctx context.Context, target string) (*AgentInfo, error)
	PromptAgent(ctx context.Context, target, text string) (*AgentInfo, error)
	Subscribe(ctx context.Context, subs []Subscription) (SubscriptionHandle, error)
	Close() error
}
