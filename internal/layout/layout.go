// Package layout builds and tears down the AgentHub pane layout using only
// live-PTY-preserving Herdr primitives: pane.split, pane.swap, pane.close,
// pane.layout and layout.set_split_ratio. It never uses layout.apply, which
// would create a replacement tab and lose running processes. The manager owns
// the authoritative pane ownership set: every pane created by a split is
// registered immediately, and only registered panes are ever closed.
package layout

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

const rollbackTimeout = 5 * time.Second

// MaxAgents is the maximum number of agent panes in the layout.
const MaxAgents = domain.MaxActiveAgents

// agentAreaPath addresses the agent-area horizontal split inside the tab root
// (root = down(agent area, TUI)).
var agentAreaPath = []bool{false}

// Manager builds the dynamic 1..4 agent layout and provides transactional
// add/remove operations. Panes are always passed in catalog order.
type Manager struct {
	client       herdr.Client
	sourcePaneID string
	cwd          string
	tabHeight    int

	mu        sync.Mutex
	ownership domain.PaneOwnership
}

// New returns a Manager that transforms sourcePaneID into the AgentHub layout
// using the given launch cwd and tab height (for the bottom ratio).
func New(client herdr.Client, sourcePaneID, cwd string, tabHeight int) *Manager {
	return &Manager{
		client:       client,
		sourcePaneID: sourcePaneID,
		cwd:          cwd,
		tabHeight:    tabHeight,
		ownership:    domain.PaneOwnership{SourcePaneID: sourcePaneID},
	}
}

// TopRatio returns the first downward split ratio for the configured height.
func (m *Manager) TopRatio() float64 {
	return config.TopRatio(m.tabHeight)
}

// Ownership returns a snapshot copy of the current ownership.
func (m *Manager) Ownership() domain.PaneOwnership {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ownership.Clone()
}

func (m *Manager) register(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ownership.Add(id)
}

func (m *Manager) unregister(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ownership.Remove(id)
}

// Create builds the bottom TUI split plus the canonical layout for `count`
// agents and returns their pane ids in catalog order. On any failure it
// closes every pane it created so far.
func (m *Manager) Create(ctx context.Context, count int) ([]string, error) {
	if count < 1 || count > MaxAgents {
		return nil, fmt.Errorf("layout: agent count %d out of range 1..%d", count, MaxAgents)
	}
	var created []string
	rollback := func() {
		rc, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
		defer cancel()
		for i := len(created) - 1; i >= 0; i-- {
			_ = m.closeOwned(rc, created[i])
		}
	}

	ratio := m.TopRatio()
	p1, err := m.client.SplitPane(ctx, herdr.SplitRequest{
		Direction:    herdr.SplitDown,
		TargetPaneID: m.sourcePaneID,
		Ratio:        &ratio,
		CWD:          m.cwd,
	})
	if err != nil {
		return nil, fmt.Errorf("split down: %w", err)
	}
	if p1 == nil || p1.PaneID == "" {
		return nil, errors.New("split down returned no pane id")
	}
	created = append(created, p1.PaneID)
	if err := m.register(p1.PaneID); err != nil {
		rollback()
		return nil, err
	}
	if _, err := m.client.SwapPanes(ctx, m.sourcePaneID, p1.PaneID); err != nil {
		rollback()
		return nil, fmt.Errorf("swap: %w", err)
	}

	current := []string{p1.PaneID}
	for i := 1; i < count; i++ {
		newPane, err := m.AddAgent(ctx, current)
		if err != nil {
			rollback()
			return nil, err
		}
		current = append(current, newPane)
	}
	return current, nil
}

// AddAgent grows the layout from len(current) to len(current)+1, creating the
// new pane at the canonical position of the next catalog index. current must
// be in catalog order. The new pane is returned and immediately owned.
func (m *Manager) AddAgent(ctx context.Context, current []string) (string, error) {
	n := len(current)
	var target string
	var dir herdr.SplitDirection
	switch n {
	case 1:
		target, dir = current[0], herdr.SplitRight
	case 2:
		target, dir = current[0], herdr.SplitDown
	case 3:
		target, dir = current[1], herdr.SplitDown
	default:
		return "", fmt.Errorf("layout: cannot add beyond %d agents", MaxAgents)
	}
	half := config.TopHorizontalRatio
	p, err := m.client.SplitPane(ctx, herdr.SplitRequest{
		Direction:    dir,
		TargetPaneID: target,
		Ratio:        &half,
		CWD:          m.cwd,
	})
	if err != nil {
		return "", fmt.Errorf("split: %w", err)
	}
	if p == nil || p.PaneID == "" {
		return "", errors.New("split returned no pane id")
	}
	if err := m.register(p.PaneID); err != nil {
		return "", err
	}
	// 2->3 and 3->4 adjust the agent-area horizontal ratio.
	if n >= 2 {
		if err := m.setAreaRatio(ctx, n+1); err != nil {
			rctx, cancel := m.rollbackCtx()
			defer cancel()
			_ = m.closeOwned(rctx, p.PaneID)
			return "", fmt.Errorf("set split ratio: %w", err)
		}
	}
	return p.PaneID, nil
}

// RemoveAgent removes targetPaneID: it swaps the target into the canonical
// deletable leaf (preserving the process), closes it, canonicalizes the
// remaining panes back to catalog order, and adjusts the ratio. On any
// failure before the close the target and layout are kept.
func (m *Manager) RemoveAgent(ctx context.Context, current []string, targetPaneID string) error {
	n := len(current)
	if n < 2 {
		return errors.New("layout: at least one active agent is required")
	}
	if !contains(current, targetPaneID) {
		return fmt.Errorf("layout: pane %s is not in the active set", targetPaneID)
	}

	// 1. Move the target to the canonical deletable leaf (the last position).
	leafPane := current[n-1]
	if targetPaneID != leafPane {
		if _, err := m.client.SwapPanes(ctx, targetPaneID, leafPane); err != nil {
			return fmt.Errorf("swap to leaf: %w", err)
		}
	}

	// 2. Close the target at the leaf. On failure the target stays owned and
	// the layout is untouched (swap already happened; the app restores it).
	if err := m.closeOwned(ctx, targetPaneID); err != nil {
		return fmt.Errorf("close %s: %w", targetPaneID, err)
	}

	// 3. Canonicalize the remaining panes to catalog order.
	remaining := make([]string, 0, n-1)
	for _, p := range current {
		if p != targetPaneID {
			remaining = append(remaining, p)
		}
	}
	if err := m.canonicalize(ctx, remaining); err != nil {
		return fmt.Errorf("canonicalize: %w", err)
	}

	// 4. Adjust the area ratio for the new count.
	return m.setAreaRatio(ctx, n-1)
}

// Canonicalize swaps panes until the reading order matches `want` (catalog
// order), using the authoritative layout. It is a no-op when already ordered.
// The app uses it to restore the layout after a failed close.
func (m *Manager) Canonicalize(ctx context.Context, want []string) error {
	return m.canonicalize(ctx, want)
}

// canonicalize swaps panes until the reading order matches `want` (catalog
// order), using the authoritative layout.
func (m *Manager) canonicalize(ctx context.Context, want []string) error {
	lay, err := m.client.PaneLayout(ctx, m.sourcePaneID)
	if err != nil {
		return err
	}
	positions := readingOrder(lay, m.sourcePaneID)
	if len(positions) != len(want) {
		return fmt.Errorf("layout: expected %d panes, found %d", len(want), len(positions))
	}
	for i := range want {
		if positions[i] == want[i] {
			continue
		}
		j := indexOf(positions, want[i])
		if j < 0 {
			return fmt.Errorf("layout: pane %s not found in layout", want[i])
		}
		if _, err := m.client.SwapPanes(ctx, positions[i], positions[j]); err != nil {
			return err
		}
		positions[i], positions[j] = positions[j], positions[i]
	}
	return nil
}

// setAreaRatio sets the agent-area horizontal split ratio for a target count
// (1 leaves the single-pane layout untouched).
func (m *Manager) setAreaRatio(ctx context.Context, n int) error {
	var ratio float64
	switch n {
	case 2, 4:
		ratio = 0.5
	case 3:
		ratio = 2.0 / 3.0
	default:
		return nil
	}
	return m.client.SetSplitRatio(ctx, herdr.SetSplitRatioRequest{Path: agentAreaPath, Ratio: ratio})
}

// readingOrder returns the non-source pane ids sorted by (y, x).
func readingOrder(lay *herdr.Layout, sourcePaneID string) []string {
	type positioned struct {
		id   string
		rect herdr.Rect
	}
	var panes []positioned
	for _, p := range lay.Panes {
		if p.PaneID == sourcePaneID {
			continue
		}
		panes = append(panes, positioned{id: p.PaneID, rect: p.Rect})
	}
	sort.SliceStable(panes, func(i, j int) bool {
		if panes[i].rect.Y != panes[j].rect.Y {
			return panes[i].rect.Y < panes[j].rect.Y
		}
		return panes[i].rect.X < panes[j].rect.X
	})
	out := make([]string, len(panes))
	for i := range panes {
		out[i] = panes[i].id
	}
	return out
}

func contains(list []string, id string) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func indexOf(list []string, id string) int {
	for i, x := range list {
		if x == id {
			return i
		}
	}
	return -1
}

// CloseCreatedPanes closes all owned panes in reverse creation order and
// never touches the source pane. Panes already gone (pane_not_found) are
// treated as closed. It is idempotent.
func (m *Manager) CloseCreatedPanes(ctx context.Context) error {
	var firstErr error
	for {
		own := m.Ownership()
		ids := own.CreatedPaneIDs()
		if len(ids) == 0 {
			break
		}
		id := ids[len(ids)-1]
		if err := m.closeOwned(ctx, id); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			m.unregister(id)
		}
	}
	return firstErr
}

// closeOwned closes a pane, treating "pane not found" as already closed, and
// removes it from ownership on success.
func (m *Manager) closeOwned(ctx context.Context, paneID string) error {
	err := m.client.ClosePane(ctx, paneID)
	if err == nil {
		m.unregister(paneID)
		return nil
	}
	if herdr.Code(err) == "pane_not_found" {
		m.unregister(paneID)
		return nil
	}
	return err
}

func (m *Manager) rollbackCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), rollbackTimeout)
}
