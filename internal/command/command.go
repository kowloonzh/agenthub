// Package command classifies raw input lines into structured actions so the
// TUI never branches on ad-hoc string comparisons. /agents is NOT a local
// command anymore; it is an ordinary broadcast.
package command

import "strings"

// Action is the structured interpretation of one submitted input line.
type Action int

const (
	// Ignore means the line is blank and must not be sent.
	Ignore Action = iota
	// Broadcast means send the text to all active agents.
	Broadcast
	// Exit means quit AgentHub.
	Exit
)

// Classify maps a raw input line to an action. Only exact "/exit" (after
// trimming surrounding whitespace) is a local command; everything else,
// including "/agents" and "/exit anything", is an ordinary broadcast.
func Classify(text string) Action {
	switch strings.TrimSpace(text) {
	case "":
		return Ignore
	case "/exit":
		return Exit
	default:
		return Broadcast
	}
}
