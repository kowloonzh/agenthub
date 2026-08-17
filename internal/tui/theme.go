package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/kowloonzh/agenthub/internal/domain"
)

var (
	hubPrefixStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#5c6370"))
	activeMarkStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#98c379"))
	inactiveMarkStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#4b5263"))
)

// theme centralizes every ANSI style so business code never embeds escape
// sequences.
var (
	// composerBG is the Composer block background. It must be visibly lighter
	// than the terminal pane background (the Alt Screen default), otherwise
	// the block padding rows render as empty cells and the composer degrades
	// into a single-line bar.
	composerBG     = lipgloss.Color("#2f343e")
	composerBorder = lipgloss.Color("#3e4451")
	accent         = lipgloss.Color("#61afef")
	dimText        = lipgloss.Color("#5c6370")
	activeMark     = lipgloss.Color("#98c379")
	inactiveMark   = lipgloss.Color("#4b5263")
	hubPrefix      = lipgloss.Color("#5c6370")
)

// statusDotStyle returns the semantic dot color for a Herdr agent status.
func statusDotStyle(s domain.AgentStatus) lipgloss.Style {
	base := lipgloss.NewStyle().Bold(true)
	switch s {
	case domain.StatusIdle:
		return base.Foreground(lipgloss.Color("#98c379"))
	case domain.StatusWorking:
		return base.Foreground(lipgloss.Color("#e5c07b"))
	case domain.StatusBlocked:
		return base.Foreground(lipgloss.Color("#e06c75"))
	case domain.StatusDone:
		return base.Foreground(lipgloss.Color("#56b6c2"))
	case domain.StatusUnavailable:
		return base.Foreground(lipgloss.Color("#be5046"))
	default:
		return base.Foreground(lipgloss.Color("#5c6370"))
	}
}

// composerBlockStyle renders the full-width content rows of the Codex-style
// input block. composerView adds renderer-safe padding rows around it.
func composerBlockStyle(width int) lipgloss.Style {
	return lipgloss.NewStyle().
		Background(composerBG).
		Width(width)
}

// composerPaddingStyle uses ordinary ASCII spaces with equal foreground and
// background colours plus reverse-video. Reverse makes Ultraviolet write the
// cells explicitly instead of collapsing the row to an erase-line operation;
// equal colours keep the reverse attribute visually neutral.
func composerPaddingStyle() lipgloss.Style {
	return lipgloss.NewStyle().
		Foreground(composerBG).
		Background(composerBG).
		Reverse(true)
}

func composerPromptStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(accent).Bold(true)
}

func composerPlaceholderStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(dimText)
}
