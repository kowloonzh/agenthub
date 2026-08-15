// Package app wires preflight, layout, agents, broadcast, and events into the
// AgentHub lifecycle. It owns no terminal rendering; the run layer bridges it
// to the TUI.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/agents"
	"github.com/kowloonzh/agenthub/internal/broadcast"
	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/layout"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

// App is the single-process AgentHub orchestrator.
type App struct {
	client herdr.Client
	env    preflight.Env

	mu    sync.Mutex
	state domain.AppState
	err   error

	layout    *layout.Manager
	ownership domain.PaneOwnership
	codexName string
	claudeName string

	tracker     *agents.Tracker
	broadcaster *broadcast.Broadcaster
	sub         herdr.SubscriptionHandle

	ctx    context.Context
	cancel context.CancelFunc

	shutdownOnce sync.Once
	shutdownErr  error

	onStatus func(domain.AgentKind, domain.AgentStatus)
}

// New returns an App in the preflight state.
func New(client herdr.Client, env preflight.Env) *App {
	return &App{
		client:  client,
		env:     env,
		state:   domain.StatePreflight,
		tracker: agents.NewTracker(nil),
	}
}

// State returns the current lifecycle state.
func (a *App) State() domain.AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

func (a *App) setState(s domain.AppState) {
	a.mu.Lock()
	a.state = s
	a.mu.Unlock()
}

// SetStatusCallback registers a sink for agent status changes (used to drive
// the TUI status bar).
func (a *App) SetStatusCallback(fn func(domain.AgentKind, domain.AgentStatus)) {
	a.mu.Lock()
	a.onStatus = fn
	a.mu.Unlock()
}

// Ownership returns the pane ownership after a successful setup.
func (a *App) Ownership() domain.PaneOwnership { return a.ownership }

// Results exposes completed broadcast results for the TUI.
func (a *App) Results() <-chan domain.BroadcastResult {
	if a.broadcaster == nil {
		return nil
	}
	return a.broadcaster.Results()
}

// Setup runs preflight → layout → subscribe → agents → broadcaster. On any
// failure it rolls back created panes and records the error.
func (a *App) Setup(ctx context.Context) error {
	a.ctx, a.cancel = context.WithCancel(ctx)

	res, err := preflight.Check(a.ctx, a.client, a.env)
	if err != nil {
		return a.fail(err)
	}

	a.setState(domain.StateLayoutCreating)
	a.layout = layout.New(a.client, res.SourcePaneID, res.CWD, res.TabHeight)
	a.ownership, err = a.layout.Create(a.ctx)
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}

	runID, err := agents.GenerateRunID()
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}
	a.codexName, a.claudeName = agents.Names(runID)

	sub, err := a.client.Subscribe(a.ctx, []herdr.Subscription{
		{Type: "pane.agent_status_changed", PaneID: a.ownership.CodexPaneID},
		{Type: "pane.agent_status_changed", PaneID: a.ownership.ClaudePaneID},
		{Type: "pane.agent_detected"},
		{Type: "pane.exited"},
		{Type: "pane.closed"},
	})
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}
	a.sub = sub
	go a.consumeEvents()

	a.setState(domain.StateAgentsStarting)
	specs := []agents.StartSpec{
		{Kind: domain.KindCodex, Name: a.codexName, PaneID: a.ownership.CodexPaneID, Timeout: config.StartupTimeout},
		{Kind: domain.KindClaude, Name: a.claudeName, PaneID: a.ownership.ClaudePaneID, Timeout: config.StartupTimeout},
	}
	if _, err := agents.StartAll(a.ctx, a.client, specs); err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}

	a.broadcaster = broadcast.New(a.client, []string{a.codexName, a.claudeName}, config.StartupTimeout)
	a.setState(domain.StateReady)
	return nil
}

// Submit enqueues a broadcast. It returns an error if setup has not completed
// or the broadcaster is shutting down.
func (a *App) Submit(text string) (uint64, error) {
	if a.broadcaster == nil {
		return 0, errors.New("app: not ready")
	}
	return a.broadcaster.Submit(text)
}

// Shutdown stops the broadcaster, closes the subscription, and closes the
// created panes (Claude then Codex). It is idempotent.
func (a *App) Shutdown() error {
	a.shutdownOnce.Do(func() {
		a.setState(domain.StateClosing)
		if a.broadcaster != nil {
			a.broadcaster.Shutdown()
		}
		if a.sub != nil {
			a.sub.Close()
		}
		if a.cancel != nil {
			a.cancel()
		}
		if err := a.cleanupPanes(); err != nil {
			a.shutdownErr = err
		}
		a.setState(domain.StateExited)
	})
	return a.shutdownErr
}

func (a *App) fail(err error) error {
	a.mu.Lock()
	a.err = err
	a.state = domain.StateError
	a.mu.Unlock()
	return err
}

func (a *App) cleanupPanes() error {
	if a.layout == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return a.layout.CloseCreatedPanes(ctx, a.ownership)
}

func (a *App) consumeEvents() {
	if a.sub == nil {
		return
	}
	for ev := range a.sub.Events() {
		agents.ApplyEvent(a.tracker, ev)
		a.notifyStatus(ev)
	}
}

func (a *App) notifyStatus(ev herdr.Event) {
	a.mu.Lock()
	onStatus := a.onStatus
	a.mu.Unlock()
	if onStatus == nil {
		return
	}

	switch ev.Event {
	case "pane_agent_status_changed":
		var d struct {
			PaneID      string            `json:"pane_id"`
			AgentStatus herdr.AgentStatus `json:"agent_status"`
		}
		if json.Unmarshal(ev.Data, &d) == nil {
			switch d.PaneID {
			case a.ownership.CodexPaneID:
				onStatus(domain.KindCodex, agents.StatusFromHerdr(d.AgentStatus))
			case a.ownership.ClaudePaneID:
				onStatus(domain.KindClaude, agents.StatusFromHerdr(d.AgentStatus))
			}
		}
	case "pane_closed", "pane_exited":
		var d struct {
			PaneID string `json:"pane_id"`
		}
		if json.Unmarshal(ev.Data, &d) == nil {
			switch d.PaneID {
			case a.ownership.CodexPaneID:
				onStatus(domain.KindCodex, domain.StatusUnavailable)
			case a.ownership.ClaudePaneID:
				onStatus(domain.KindClaude, domain.StatusUnavailable)
			}
		}
	}
}
