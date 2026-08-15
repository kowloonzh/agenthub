// Package config holds v1 defaults and the internal configuration model. v1
// does not read any user configuration file; these values are fixed.
package config

import (
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
)

const (
	// StartupTimeout is the default agent start timeout.
	StartupTimeout = 30 * time.Second

	// MessageSizeLimit caps a single JSON Lines message on the wire (1 MiB).
	MessageSizeLimit = 1 << 20

	// MaxAgentNameLen is the maximum total agent name length (Herdr-safe).
	MaxAgentNameLen = 32

	// TopRatioMin / TopRatioMax bound the first downward split ratio.
	TopRatioMin = 0.65
	TopRatioMax = 0.85

	// BottomHeightTargetMin / Max bound the target bottom pane height in rows.
	BottomHeightTargetMin = 7
	BottomHeightTargetMax = 12

	// TopHorizontalRatio is the fixed left/right split ratio.
	TopHorizontalRatio = 0.5
)

// Agents returns the fixed v1 agent definitions in launch order: Codex then
// Claude Code.
func Agents() []domain.AgentKind {
	return []domain.AgentKind{domain.KindCodex, domain.KindClaude}
}

// TopRatio computes the first downward split ratio (the top fraction) for a
// tab of the given height (in rows), so the bottom pane is 7..12 rows and the
// top fraction is clamped to [TopRatioMin, TopRatioMax]. Height <= 0 uses the
// default.
func TopRatio(tabHeight int) float64 {
	if tabHeight <= 0 {
		return TopRatioMax
	}
	target := BottomHeightTargetMax
	if tabHeight < BottomHeightTargetMax {
		target = BottomHeightTargetMin
	}
	top := float64(tabHeight - target)
	if top < 0 {
		top = 0
	}
	ratio := top / float64(tabHeight)
	if ratio < TopRatioMin {
		return TopRatioMin
	}
	if ratio > TopRatioMax {
		return TopRatioMax
	}
	return ratio
}
