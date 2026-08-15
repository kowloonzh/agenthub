package tui

import "strings"

// InputAction classifies what a submitted input line should do.
type InputAction int

const (
	// ActionNone means the input is blank and must not be sent.
	ActionNone InputAction = iota
	// ActionSubmit means broadcast the text to all agents.
	ActionSubmit
	// ActionExit means quit AgentHub.
	ActionExit
)

// Classify maps a raw input line to an action. Whitespace-only input is none;
// "/exit" (with optional surrounding whitespace) exits; everything else is a
// broadcast. Notably "/exit anything" broadcasts.
func Classify(text string) InputAction {
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "":
		return ActionNone
	case trimmed == "/exit":
		return ActionExit
	default:
		return ActionSubmit
	}
}
