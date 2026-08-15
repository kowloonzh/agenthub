package layout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

const rollbackTimeout = 5 * time.Second

// Manager builds and tears down the AgentHub three-pane layout.
type Manager struct {
	client       herdr.Client
	sourcePaneID string
	cwd          string
	tabHeight    int
}

// New returns a Manager that transforms sourcePaneID into the AgentHub layout
// using the given launch cwd and tab height (for the bottom ratio).
func New(client herdr.Client, sourcePaneID, cwd string, tabHeight int) *Manager {
	return &Manager{client: client, sourcePaneID: sourcePaneID, cwd: cwd, tabHeight: tabHeight}
}

// TopRatio returns the first downward split ratio for the configured height.
func (m *Manager) TopRatio() float64 {
	return config.TopRatio(m.tabHeight)
}

// Create performs split down → swap → split right and returns ownership of the
// two created panes (Codex = top-left, Claude = top-right). On any failure it
// closes every pane it created so far and returns the error.
func (m *Manager) Create(ctx context.Context) (domain.PaneOwnership, error) {
	own := domain.PaneOwnership{SourcePaneID: m.sourcePaneID}
	var created []string

	rollback := func() {
		rc, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
		defer cancel()
		for i := len(created) - 1; i >= 0; i-- {
			_ = m.client.ClosePane(rc, created[i])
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
		return own, fmt.Errorf("split down: %w", err)
	}
	if p1 == nil || p1.PaneID == "" {
		rollback()
		return own, errors.New("split down returned no pane id")
	}
	created = append(created, p1.PaneID)
	own.CodexPaneID = p1.PaneID

	if _, err := m.client.SwapPanes(ctx, m.sourcePaneID, p1.PaneID); err != nil {
		rollback()
		return own, fmt.Errorf("swap: %w", err)
	}

	half := config.TopHorizontalRatio
	p2, err := m.client.SplitPane(ctx, herdr.SplitRequest{
		Direction:    herdr.SplitRight,
		TargetPaneID: p1.PaneID,
		Ratio:        &half,
		CWD:          m.cwd,
	})
	if err != nil {
		rollback()
		return own, fmt.Errorf("split right: %w", err)
	}
	if p2 == nil || p2.PaneID == "" {
		rollback()
		return own, errors.New("split right returned no pane id")
	}
	created = append(created, p2.PaneID)
	own.ClaudePaneID = p2.PaneID

	return own, nil
}

// CloseCreatedPanes closes the created panes (Claude first, then Codex) and
// never touches the source pane. It is idempotent and returns the first error.
func (m *Manager) CloseCreatedPanes(ctx context.Context, own domain.PaneOwnership) error {
	var firstErr error
	for _, id := range own.CreatedPaneIDs() {
		if err := m.client.ClosePane(ctx, id); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
