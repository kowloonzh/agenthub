// Package tui implements the Bubble Tea user interface. It owns only input and
// rendering; it never talks to the Herdr socket directly. It communicates with
// the app layer via messages.
package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/domain"
)

// SubmitMsg requests a broadcast of Text.
type SubmitMsg struct {
	Text string
}

// QuitMsg requests shutdown.
type QuitMsg struct{}

// StateMsg sets the application state.
type StateMsg struct {
	State domain.AppState
}

// AgentStatusMsg updates one agent's display status.
type AgentStatusMsg struct {
	Kind   domain.AgentKind
	Status domain.AgentStatus
}

// BroadcastResultMsg updates the last broadcast result.
type BroadcastResultMsg struct {
	Result domain.BroadcastResult
}

// ErrorMsg puts the TUI into the error state.
type ErrorMsg struct {
	Err error
}

// Model is the Bubble Tea model.
type Model struct {
	state domain.AppState
	err   error

	textarea textarea.Model
	width    int
	height   int

	codexStatus  domain.AgentStatus
	claudeStatus domain.AgentStatus
	last         *domain.BroadcastResult
}

// New returns a Model with the given initial state.
func New(initial domain.AppState) Model {
	ta := textarea.New()
	km := ta.KeyMap
	km.InsertNewline = key.NewBinding(key.WithKeys("shift+enter"))
	ta.KeyMap = km
	ta.Placeholder = "> 输入消息"
	ta.ShowLineNumbers = false
	_ = ta.Focus()
	return Model{
		state:        initial,
		textarea:     ta,
		codexStatus:  domain.StatusUnknown,
		claudeStatus: domain.StatusUnknown,
	}
}

// Init satisfies tea.Model.
func (m Model) Init() tea.Cmd { return nil }

func (m Model) canSend() bool {
	return m.state == domain.StateReady || m.state == domain.StateBroadcasting
}

func (m Model) handleEnter() (tea.Model, tea.Cmd) {
	switch Classify(m.textarea.Value()) {
	case ActionExit:
		return m, quitCmd()
	case ActionSubmit:
		if !m.canSend() {
			return m, nil
		}
		text := m.textarea.Value()
		m.textarea.Reset()
		return m, submitCmd(text)
	default:
		return m, nil
	}
}

// Update satisfies tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, quitCmd()
		case "enter":
			return m.handleEnter()
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(max(1, msg.Width-2))
		return m, nil
	case StateMsg:
		m.state = msg.State
		return m, nil
	case AgentStatusMsg:
		switch msg.Kind {
		case domain.KindCodex:
			m.codexStatus = msg.Status
		case domain.KindClaude:
			m.claudeStatus = msg.Status
		}
		return m, nil
	case BroadcastResultMsg:
		r := msg.Result
		m.last = &r
		if m.state == domain.StateBroadcasting {
			m.state = domain.StateReady
		}
		return m, nil
	case ErrorMsg:
		m.state = domain.StateError
		m.err = msg.Err
		return m, nil
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m, cmd
}

// View renders the UI.
func (m Model) View() tea.View {
	status := m.statusLine()
	sep := strings.Repeat("─", m.lineWidth())
	input := m.textarea.View()
	help := "Enter 发送  Shift+Enter 换行  /exit 退出"
	last := m.lastResultLine()

	parts := []string{status, sep, input, sep}
	if m.state == domain.StateError {
		msg := "未知错误"
		if m.err != nil {
			msg = m.err.Error()
		}
		parts = append(parts, "错误: "+msg)
	} else {
		parts = append(parts, help)
		if last != "" {
			parts = append(parts, last)
		}
	}
	return tea.NewView(strings.Join(parts, "\n"))
}

func (m Model) statusLine() string {
	if m.state == domain.StateError {
		return "AgentHub  ✗ error"
	}
	label := string(m.state)
	return fmt.Sprintf("AgentHub  Codex %s  Claude %s", statusDot(m.codexStatus), statusDot(m.claudeStatus)) + "  [" + label + "]"
}

func (m Model) lastResultLine() string {
	if m.last == nil {
		return ""
	}
	byTarget := map[string]domain.TargetResult{}
	for _, r := range m.last.Results {
		byTarget[r.Target] = r
	}
	codex := resultMark(byTarget, "codex")
	claude := resultMark(byTarget, "claude")
	line := fmt.Sprintf("Last #%d  Codex %s  Claude %s", m.last.Sequence, codex, claude)
	return line
}

// resultMark finds the result for the given agent kind by matching the target
// name suffix (agent names are "ah_<runid>_codex" / "ah_<runid>_claude").
func resultMark(results map[string]domain.TargetResult, kind string) string {
	suffix := "_" + kind
	for name, r := range results {
		if strings.HasSuffix(name, suffix) {
			if r.OK {
				return "✓"
			}
			return "✗ " + r.ErrCode
		}
	}
	return "?"
}

func statusDot(s domain.AgentStatus) string {
	switch s {
	case domain.StatusWorking:
		return "● working"
	case domain.StatusIdle:
		return "● idle"
	case domain.StatusBlocked:
		return "● blocked"
	case domain.StatusDone:
		return "● done"
	case domain.StatusUnavailable:
		return "✗ unavailable"
	default:
		return "○ unknown"
	}
}

func (m Model) lineWidth() int {
	if m.width < 2 {
		return 0
	}
	return m.width
}

func submitCmd(text string) tea.Cmd {
	return func() tea.Msg { return SubmitMsg{Text: text} }
}

func quitCmd() tea.Cmd {
	return func() tea.Msg { return QuitMsg{} }
}
