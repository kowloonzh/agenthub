// Package app wires preflight, layout, agents, broadcast, events, and the
// transactional enable/disable of dynamic active agents into the AgentHub v2
// lifecycle. It owns no terminal rendering; the run layer bridges it to the
// TUI.
package app

import (
	"context"
	"errors"
	"fmt"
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

// ErrUpdating is returned when a mutation is attempted while one is running.
var ErrUpdating = errors.New("app: an agent membership mutation is in progress")

// instanceRef maps a pane or runtime name to its agent instance.
type instanceRef struct {
	AgentID    string
	Generation uint64
}

// App is the single-process AgentHub orchestrator.
type App struct {
	client herdr.Client
	env    preflight.Env
	cfg    *config.Config

	mu    sync.Mutex
	state domain.AppState
	err   error

	layout    *layout.Manager
	active    *domain.AgentSet
	runID     string
	lastGen   map[string]uint64 // highest generation ever used per agent
	paneIndex map[string]instanceRef
	nameIndex map[string]instanceRef

	broadcaster *broadcast.Broadcaster
	subs        []herdr.SubscriptionHandle
	subsMu      sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc

	mutationMu   sync.Mutex
	shutdownOnce sync.Once
	shutdownErr  error

	onStatus func(domain.AgentStatusUpdate)
}

// New returns an App in the preflight state.
func New(client herdr.Client, env preflight.Env, cfg *config.Config) *App {
	if cfg == nil {
		cfg = &config.Config{}
	}
	return &App{
		client:    client,
		env:       env,
		cfg:       cfg,
		state:     domain.StatePreflight,
		active:    domain.NewAgentSet(cfg.Catalog),
		lastGen:   make(map[string]uint64),
		paneIndex: make(map[string]instanceRef),
		nameIndex: make(map[string]instanceRef),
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

// Catalog returns the configured agent catalog.
func (a *App) Catalog() *domain.Catalog { return a.cfg.Catalog }

// ActiveAgents returns the active instances in catalog order.
func (a *App) ActiveAgents() []domain.ActiveAgent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active.Ordered()
}

// SetStatusCallback registers a sink for agent status changes.
func (a *App) SetStatusCallback(fn func(domain.AgentStatusUpdate)) {
	a.mu.Lock()
	a.onStatus = fn
	a.mu.Unlock()
}

func (a *App) publishStatus(u domain.AgentStatusUpdate) {
	a.mu.Lock()
	onStatus := a.onStatus
	a.mu.Unlock()
	if onStatus != nil {
		onStatus(u)
	}
}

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

	initial := a.cfg.InitialDefinitions()
	if len(initial) < 1 || len(initial) > domain.MaxActiveAgents {
		a.cleanupPanes()
		return a.fail(fmt.Errorf("initial agent count %d out of range", len(initial)))
	}

	a.setState(domain.StateLayoutCreating)
	a.layout = layout.New(a.client, res.SourcePaneID, res.CWD, res.TabHeight)
	panes, err := a.layout.Create(a.ctx, len(initial))
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}

	runID, err := agents.GenerateRunID()
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}
	a.runID = runID

	if err := a.subscribePanes(a.ctx, panes...); err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}

	a.setState(domain.StateAgentsStarting)
	specs := make([]agents.StartSpec, len(initial))
	for i, def := range initial {
		specs[i] = agents.StartSpec{
			Kind:    def.Kind,
			Name:    agents.RuntimeName(runID, def.ID, 1),
			PaneID:  panes[i],
			Args:    def.Args,
			Timeout: def.Timeout,
		}
	}
	results, err := agents.StartAll(a.ctx, a.client, specs)
	if err != nil {
		a.cleanupPanes()
		return a.fail(err)
	}

	a.mu.Lock()
	for i, def := range initial {
		status := domain.StatusUnknown
		if results[i].Agent != nil {
			status = agents.StatusFromHerdr(results[i].Agent.AgentStatus)
		}
		aa := domain.ActiveAgent{
			Definition:  def,
			RuntimeName: specs[i].Name,
			PaneID:      panes[i],
			Status:      status,
			Generation:  1,
		}
		_ = a.active.Add(def)
		a.active.UpdateInstance(aa)
		a.lastGen[def.ID] = 1
		a.paneIndex[panes[i]] = instanceRef{AgentID: def.ID, Generation: 1}
		a.nameIndex[specs[i].Name] = instanceRef{AgentID: def.ID, Generation: 1}
	}
	a.mu.Unlock()

	a.broadcaster = broadcast.New(a.client, a.cfg.PromptTimeout)
	a.broadcaster.SetTargets(a.currentTargets())
	a.setState(domain.StateReady)
	return nil
}

// subscribePanes opens a subscription covering agent-status events for the
// given panes plus the pane-level lifecycle events. Handles accumulate: panes
// created later (enable candidates) subscribe individually.
func (a *App) subscribePanes(ctx context.Context, paneIDs ...string) error {
	subs := make([]herdr.Subscription, 0, len(paneIDs)+3)
	for _, id := range paneIDs {
		subs = append(subs, herdr.Subscription{Type: "pane.agent_status_changed", PaneID: id})
	}
	subs = append(subs,
		herdr.Subscription{Type: "pane.agent_detected"},
		herdr.Subscription{Type: "pane.exited"},
		herdr.Subscription{Type: "pane.closed"},
	)
	h, err := a.client.Subscribe(ctx, subs)
	if err != nil {
		return err
	}
	a.subsMu.Lock()
	a.subs = append(a.subs, h)
	a.subsMu.Unlock()
	go a.consumeEvents(h)
	return nil
}

// currentTargets returns the broadcast target set for the active agents.
func (a *App) currentTargets() []broadcast.Target {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.targetsLocked()
}

func (a *App) targetsLocked() []broadcast.Target {
	active := a.active.Ordered()
	out := make([]broadcast.Target, 0, len(active))
	for _, aa := range active {
		out = append(out, broadcast.Target{AgentID: aa.Definition.ID, RuntimeName: aa.RuntimeName})
	}
	return out
}

// Submit enqueues a broadcast. It returns an error if setup has not completed
// or the broadcaster is shutting down or updating agents.
func (a *App) Submit(text string) (uint64, error) {
	if a.broadcaster == nil {
		return 0, errors.New("app: not ready")
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	if state == domain.StateUpdatingAgents {
		return 0, ErrUpdating
	}
	return a.broadcaster.Submit(text)
}

// EnableAgent starts a new instance of definitionID and adds it to the
// broadcast targets. On any recoverable failure the candidate is rolled back
// and the old active set and targets are kept.
func (a *App) EnableAgent(ctx context.Context, agentID string) error {
	def, ok := a.cfg.Catalog.ByID(agentID)
	if !ok {
		return fmt.Errorf("app: unknown agent definition %q", agentID)
	}

	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()

	a.mu.Lock()
	if a.state != domain.StateReady {
		a.mu.Unlock()
		return fmt.Errorf("app: cannot update agents while %s", a.state)
	}
	if _, active := a.active.ByID(agentID); active {
		a.mu.Unlock()
		return fmt.Errorf("app: agent %q is already active", agentID)
	}
	if a.active.Len() >= domain.MaxActiveAgents {
		a.mu.Unlock()
		return fmt.Errorf("app: cannot activate more than %d agents", domain.MaxActiveAgents)
	}
	a.mu.Unlock()

	a.setState(domain.StateUpdatingAgents)
	defer func() { a.setState(domain.StateReady) }()

	// 1. Broadcast barrier.
	if err := a.broadcaster.BeginMutation(a.cfg.PromptTimeout); err != nil {
		return fmt.Errorf("enable: drain: %w", err)
	}
	abort := func(targets []broadcast.Target) { a.broadcaster.EndMutation(targets) }

	// 2. Create the candidate pane at the canonical position.
	current := a.orderedPanes()
	newPane, err := a.layout.AddAgent(a.ctx, current)
	if err != nil {
		abort(nil)
		return fmt.Errorf("enable %q: %w", agentID, err)
	}

	// 3. New generation and runtime name.
	a.mu.Lock()
	gen := a.nextGeneration(agentID)
	a.mu.Unlock()
	name := agents.RuntimeName(a.runID, agentID, gen)

	// 4. Track the candidate and subscribe to its events.
	a.mu.Lock()
	a.paneIndex[newPane] = instanceRef{AgentID: agentID, Generation: gen}
	a.mu.Unlock()
	if err := a.subscribePanes(a.ctx, newPane); err != nil {
		_ = a.rollbackCandidate(current, newPane)
		a.mu.Lock()
		delete(a.paneIndex, newPane)
		a.mu.Unlock()
		abort(nil)
		return fmt.Errorf("enable %q: subscribe: %w", agentID, err)
	}

	// 5. Start the agent in the candidate pane.
	spec := agents.StartSpec{Kind: def.Kind, Name: name, PaneID: newPane, Args: def.Args, Timeout: def.Timeout}
	results, startErr := agents.StartAll(a.ctx, a.client, []agents.StartSpec{spec})
	if startErr != nil {
		rbErr := a.rollbackCandidate(current, newPane)
		a.mu.Lock()
		delete(a.paneIndex, newPane)
		a.mu.Unlock()
		abort(nil)
		if rbErr != nil {
			return fmt.Errorf("enable %q failed (%v); candidate rollback also failed (%v): degraded", agentID, startErr, rbErr)
		}
		return fmt.Errorf("enable %q: %w", agentID, startErr)
	}

	// 6. §13 step 9: restore catalog order with the candidate at its catalog
	// index. From spec shapes this is a no-op; it matters when the candidate
	// inserts before the current tail (e.g. re-enabling claude).
	want := a.catalogOrderWith(agentID, newPane)
	if err := a.layout.Canonicalize(a.ctx, want); err != nil {
		rbErr := a.rollbackCandidate(current, newPane)
		a.mu.Lock()
		delete(a.paneIndex, newPane)
		a.mu.Unlock()
		abort(nil)
		if rbErr != nil {
			return fmt.Errorf("enable %q: canonicalize: %v; candidate rollback also failed (%v): degraded", agentID, err, rbErr)
		}
		return fmt.Errorf("enable %q: canonicalize: %w", agentID, err)
	}

	// 7. Commit: active set, indexes, and broadcast targets.
	status := domain.StatusUnknown
	if len(results) > 0 && results[0].Agent != nil {
		status = agents.StatusFromHerdr(results[0].Agent.AgentStatus)
	}
	aa := domain.ActiveAgent{
		Definition:  def,
		RuntimeName: name,
		PaneID:      newPane,
		Status:      status,
		Generation:  gen,
	}
	a.mu.Lock()
	_ = a.active.Add(def)
	a.active.UpdateInstance(aa)
	a.lastGen[agentID] = gen
	a.paneIndex[newPane] = instanceRef{AgentID: agentID, Generation: gen}
	a.nameIndex[name] = instanceRef{AgentID: agentID, Generation: gen}
	targets := a.targetsLocked()
	a.mu.Unlock()

	a.broadcaster.EndMutation(targets)
	a.publishStatus(domain.AgentStatusUpdate{AgentID: agentID, Generation: gen, Status: status})
	return nil
}

// DisableAgent stops an active agent, removes it from the broadcast targets,
// and keeps the remaining agents running. Closing the last active agent is
// rejected. A successful close is never re-added to the targets even if the
// subsequent layout normalization fails (degraded).
func (a *App) DisableAgent(ctx context.Context, agentID string) error {
	a.mutationMu.Lock()
	defer a.mutationMu.Unlock()

	a.mu.Lock()
	if a.state != domain.StateReady {
		a.mu.Unlock()
		return fmt.Errorf("app: cannot update agents while %s", a.state)
	}
	aa, active := a.active.ByID(agentID)
	if !active {
		a.mu.Unlock()
		return fmt.Errorf("app: agent %q is not active", agentID)
	}
	if a.active.Len() <= domain.MinActiveAgents {
		a.mu.Unlock()
		return fmt.Errorf("app: at least one active agent is required")
	}
	a.mu.Unlock()

	a.setState(domain.StateUpdatingAgents)
	defer func() { a.setState(domain.StateReady) }()

	// 1. Broadcast barrier.
	if err := a.broadcaster.BeginMutation(a.cfg.PromptTimeout); err != nil {
		return fmt.Errorf("disable: drain: %w", err)
	}
	abort := func(targets []broadcast.Target) { a.broadcaster.EndMutation(targets) }

	// 2. Move the target to the canonical deletable leaf and close it.
	current := a.orderedPanes()
	err := a.layout.RemoveAgent(a.ctx, current, aa.PaneID)
	if err != nil {
		if a.layout.Ownership().Owns(aa.PaneID) {
			// The close never succeeded; restore catalog order and keep
			// everything.
			_ = a.layout.Canonicalize(a.ctx, current)
			abort(nil)
			return fmt.Errorf("disable %q: %w", agentID, err)
		}
		// The close succeeded but normalization failed: degraded. Remove the
		// closed instance from the active set and targets immediately.
		a.mu.Lock()
		_ = a.active.Remove(agentID)
		delete(a.paneIndex, aa.PaneID)
		delete(a.nameIndex, aa.RuntimeName)
		targets := a.targetsLocked()
		a.mu.Unlock()
		a.broadcaster.EndMutation(targets)
		return fmt.Errorf("disable %q: closed but layout normalization failed (%v): degraded", agentID, err)
	}

	// 3. Commit: active set, indexes, and broadcast targets.
	a.mu.Lock()
	_ = a.active.Remove(agentID)
	delete(a.paneIndex, aa.PaneID)
	delete(a.nameIndex, aa.RuntimeName)
	targets := a.targetsLocked()
	a.mu.Unlock()

	a.broadcaster.EndMutation(targets)
	return nil
}

// orderedPanes returns the active pane ids in catalog order.
func (a *App) orderedPanes() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	active := a.active.Ordered()
	out := make([]string, 0, len(active))
	for _, aa := range active {
		out = append(out, aa.PaneID)
	}
	return out
}

// catalogOrderWith returns the pane ids in catalog order after inserting the
// candidate for agentID at its definition's catalog position.
func (a *App) catalogOrderWith(agentID, candidate string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	paneOf := make(map[string]string, a.active.Len())
	for _, aa := range a.active.Ordered() {
		paneOf[aa.Definition.ID] = aa.PaneID
	}
	out := make([]string, 0, a.active.Len()+1)
	for _, d := range a.cfg.Catalog.Definitions {
		if d.ID == agentID {
			out = append(out, candidate)
			continue
		}
		if p, ok := paneOf[d.ID]; ok {
			out = append(out, p)
		}
	}
	return out
}

// nextGeneration returns the next generation for an agent definition. It
// keeps increasing across disable/enable cycles.
func (a *App) nextGeneration(agentID string) uint64 {
	return a.lastGen[agentID] + 1
}

// rollbackCandidate closes the candidate pane created by an enable, restoring
// the previous layout and ratio.
func (a *App) rollbackCandidate(current []string, candidate string) error {
	withCandidate := append(append([]string(nil), current...), candidate)
	rctx, cancel := a.rollbackCtx()
	defer cancel()
	return a.layout.RemoveAgent(rctx, withCandidate, candidate)
}

func (a *App) rollbackCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

// Shutdown stops accepting broadcasts, aborts any in-flight mutation, closes
// every owned pane (active and uncommitted candidates), and closes the
// subscriptions. It is idempotent.
func (a *App) Shutdown() error {
	a.shutdownOnce.Do(func() {
		a.setState(domain.StateClosing)
		if a.cancel != nil {
			a.cancel()
		}
		if a.broadcaster != nil {
			a.broadcaster.Shutdown()
		}
		// Wait for an in-progress mutation to abort before touching panes.
		a.mutationMu.Lock()
		defer a.mutationMu.Unlock()

		a.subsMu.Lock()
		for _, h := range a.subs {
			_ = h.Close()
		}
		a.subsMu.Unlock()

		if a.layout != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			a.shutdownErr = a.layout.CloseCreatedPanes(ctx)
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

func (a *App) cleanupPanes() {
	if a.layout == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = a.layout.CloseCreatedPanes(ctx)
}

func (a *App) consumeEvents(h herdr.SubscriptionHandle) {
	for ev := range h.Events() {
		a.applyEvent(ev)
	}
}

// applyEvent maps a subscription event onto the active agents. Only panes
// registered in the index whose generation matches the current active
// instance may update status; stale panes and pending candidates are ignored.
func (a *App) applyEvent(ev herdr.Event) {
	paneID, status, terminal, ok := agents.StatusFromEvent(ev)
	if !ok {
		return
	}
	a.mu.Lock()
	ref, found := a.paneIndex[paneID]
	if !found {
		a.mu.Unlock()
		return
	}
	aa, active := a.active.ByID(ref.AgentID)
	if !active || aa.Generation != ref.Generation {
		a.mu.Unlock()
		return
	}
	if terminal {
		aa.Status = domain.StatusUnavailable
	} else {
		aa.Status = status
	}
	a.active.UpdateInstance(aa)
	update := domain.AgentStatusUpdate{AgentID: ref.AgentID, Generation: ref.Generation, Status: aa.Status}
	a.mu.Unlock()
	a.publishStatus(update)
}
