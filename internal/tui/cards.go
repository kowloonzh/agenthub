package tui

import (
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/kowloonzh/agenthub/internal/domain"
)

// cardHit is the plain-cell hitbox of one agent card in the control bar row.
type cardHit struct {
	agentID string
	x       int
	width   int
}

// CardHit is the exported hitbox of one agent card.
type CardHit struct {
	AgentID string
	X       int
	Width   int
}

// CardHitboxes returns the current card hitboxes (used by tests and the run
// bridge to simulate mouse clicks).
func (m Model) CardHitboxes() []CardHit {
	_, hits := m.cardRow()
	out := make([]CardHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, CardHit{AgentID: h.agentID, X: h.x, Width: h.width})
	}
	return out
}

// cardRow renders the persistent agent control bar (always line 1) and the
// per-card hitboxes. Both View and mouse handling derive from this function,
// so the hitboxes always match the rendered cells, including CJK labels.
func (m Model) cardRow() (string, []cardHit) {
	n := m.catalog.Len()
	prefix := "AgentHub  "
	prefixStyled := hubPrefixStyle.Render(prefix)

	// Label budget: available cells minus prefix and card separators, divided
	// across cards, minus the fixed card chrome ("[✓ x ●]" = 6, "[□ x]" = 4).
	width := m.width
	if width <= 0 {
		width = 80
	}
	avail := width - runewidth.StringWidth(prefix) - 2*(n-1)
	chrome := 6 // worst case: active card
	perCard := avail / n
	labelBudget := perCard - chrome
	if labelBudget < 1 {
		labelBudget = 1
	}

	var b strings.Builder
	b.WriteString(prefixStyled)
	var hits []cardHit
	x := runewidth.StringWidth(prefix)
	for _, def := range m.catalog.Definitions {
		aa, active := m.agents[def.ID]
		pending := m.updating[def.ID]
		visibleActive := active || pending
		label := truncateCells(def.DisplayName(), labelBudget)
		var card string
		if visibleActive {
			status := aa.Status
			if pending {
				status = domain.StatusWorking
			}
			dot := statusDotStyle(status).Render("●")
			mark := activeMarkStyle.Render("✓")
			card = "[" + mark + " " + label + " " + dot + "]"
		} else {
			mark := inactiveMarkStyle.Render("□")
			card = "[" + mark + " " + label + "]"
		}
		b.WriteString(card)
		w := runewidth.StringWidth("[" + markPlain(visibleActive) + " " + label + cardTail(visibleActive))
		hits = append(hits, cardHit{agentID: def.ID, x: x, width: w})
		x += w
		if def.ID != m.catalog.Definitions[n-1].ID {
			b.WriteString("  ")
			x += 2
		}
	}
	return b.String(), hits
}

func markPlain(active bool) string {
	if active {
		return "✓"
	}
	return "□"
}

func cardTail(active bool) string {
	if active {
		return " ●]"
	}
	return "]"
}

// truncateCells truncates s to at most max cells of display width without
// splitting a wide (CJK) rune.
func truncateCells(s string, max int) string {
	if max <= 0 {
		return ""
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > max {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String()
}
