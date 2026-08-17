// Package config discovers, loads, and strictly validates the AgentHub v2
// configuration. Configuration errors must surface before any Herdr write.
package config

import (
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
)

const (
	// StartupTimeout is the default agent start timeout.
	StartupTimeout = 30 * time.Second

	// PromptTimeout is the default per-prompt submission timeout.
	PromptTimeout = 30 * time.Second

	// MinTimeout / MaxTimeout bound startup, per-agent, and prompt timeouts.
	MinTimeout = 1 * time.Second
	MaxTimeout = 300 * time.Second

	// MessageSizeLimit caps a single JSON Lines message on the wire (1 MiB).
	MessageSizeLimit = 1 << 20

	// MaxAgentNameLen is the maximum total agent name length (Herdr-safe).
	MaxAgentNameLen = 32

	// TopRatioMin / TopRatioMax bound the first downward split ratio.
	TopRatioMin = 0.65
	// TopRatioMax = 0.9 keeps the ~7-row bottom target for normal terminals
	// (up to ~70 rows, including 58/59-row tabs) before clamping.
	TopRatioMax = 0.9

	// BottomHeightTarget is the target bottom pane height in rows.
	BottomHeightTarget = 7

	// TopHorizontalRatio is the fixed left/right split ratio.
	TopHorizontalRatio = 0.5

	// Config size and shape limits.
	MaxConfigSize       = 1 << 20
	MaxAgentDefinitions = 8
	MaxInitialAgents    = domain.MaxActiveAgents
	MaxIDLen            = 64
	MaxLabelLen         = 64
	MaxKindLen          = 64
	MaxArgsPerAgent     = 64
	MaxArgLen           = 4096
	MaxTotalArgsBytes   = 64 << 10

	// DefaultInitialCount is how many definitions start by default when
	// initial_agents is absent and the catalog has at least two entries.
	DefaultInitialCount = 2
)

// Config is the validated AgentHub v2 configuration.
type Config struct {
	Version int
	// Source is the config file path, or "builtin" for the default config.
	Source string
	// InitialAgents holds the 1～4 agent IDs active at startup, in catalog
	// order (either from initial_agents or the default selection).
	InitialAgents  []string
	StartupTimeout time.Duration
	PromptTimeout  time.Duration
	Catalog        *domain.Catalog
}

// InitialDefinitions returns the definitions active at startup, in catalog
// order. It is a defensive copy.
func (c *Config) InitialDefinitions() []domain.AgentDefinition {
	if c == nil || c.Catalog == nil {
		return nil
	}
	out := make([]domain.AgentDefinition, 0, len(c.InitialAgents))
	for _, def := range c.Catalog.Definitions {
		for _, id := range c.InitialAgents {
			if def.ID == id {
				out = append(out, def)
				break
			}
		}
	}
	return out
}

// builtinConfig returns the v1-compatible default configuration.
func builtinConfig() *Config {
	defs := []domain.AgentDefinition{
		{ID: "codex", Label: "Codex", Kind: "codex", Timeout: StartupTimeout},
		{ID: "claude", Label: "Claude", Kind: "claude", Timeout: StartupTimeout},
	}
	cat, _ := domain.NewCatalog(defs)
	return &Config{
		Version:        1,
		Source:         "builtin",
		InitialAgents:  []string{"codex", "claude"},
		StartupTimeout: StartupTimeout,
		PromptTimeout:  PromptTimeout,
		Catalog:        cat,
	}
}

// TopRatio computes the first downward split ratio (the top fraction) for a
// tab of the given height (in rows), so the bottom pane is about
// BottomHeightTarget rows. The top fraction is clamped to [TopRatioMin,
// TopRatioMax] only for extreme terminal sizes. Height <= 0 uses the
// default.
func TopRatio(tabHeight int) float64 {
	if tabHeight <= 0 {
		return TopRatioMax
	}
	top := float64(tabHeight - BottomHeightTarget)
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
