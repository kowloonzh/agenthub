// Package tui implements the Bubble Tea user interface. It owns only input
// and rendering; it never talks to the Herdr socket directly. Agent
// membership changes are triggered exclusively by mouse clicks on the
// persistent control-bar cards; keyboard input always belongs to the
// Composer.
package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/kowloonzh/agenthub/internal/command"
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

// AgentStatusMsg updates one agent's display status (dot color).
type AgentStatusMsg struct {
	Update domain.AgentStatusUpdate
}

// BroadcastResultMsg updates the last broadcast result (footer).
type BroadcastResultMsg struct {
	Result domain.BroadcastResult
}

// ErrorMsg puts the TUI into the error state.
type ErrorMsg struct {
	Err error
}

// EnableAgentMsg asks the app to enable (start) an agent.
type EnableAgentMsg struct {
	AgentID string
}

// DisableAgentMsg asks the app to disable (stop) an agent.
type DisableAgentMsg struct {
	AgentID string
}

// MutationResultMsg reports the outcome of an enable/disable mutation.
type MutationResultMsg struct {
	AgentID string
	Enable  bool
	OK      bool
	Err     error
	// Active is the new active set on success; nil on failure.
	Active []domain.ActiveAgent
}

// ArmExpiredMsg disarms a pending working/blocked close confirmation.
type ArmExpiredMsg struct {
	AgentID string
}

// armedState tracks a pending working/blocked close confirmation.
type armedState struct {
	agentID string
}

// Model is the Bubble Tea model.
type Model struct {
	state domain.AppState
	err   error

	catalog *domain.Catalog
	agents  map[string]domain.ActiveAgent // active instances by Definition ID

	textarea textarea.Model
	width    int
	height   int

	last     *domain.BroadcastResult
	footer   string
	armed    *armedState
	updating map[string]bool
}

// New returns a Model with the given initial state, catalog, and active set.
func New(initial domain.AppState, catalog *domain.Catalog, active []domain.ActiveAgent) Model {
	ta := textarea.New()
	km := ta.KeyMap
	km.InsertNewline = key.NewBinding(key.WithKeys("shift+enter"))
	ta.KeyMap = km
	ta.Placeholder = "输入消息"
	ta.ShowLineNumbers = false
	ta.SetPromptFunc(4, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "  › "
		}
		return "    "
	})
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = 3
	ta.SetWidth(60)
	ta.SetHeight(1)
	st := textarea.DefaultDarkStyles()
	st.Focused.Prompt = composerPromptStyle()
	st.Focused.Placeholder = composerPlaceholderStyle()
	st.Focused.Base = lipgloss.NewStyle().Background(composerBG)
	// The default dark cursor line fills with black (color 0), which renders
	// as a black bar against the block background. Force it to the block
	// background so the whole input area reads as one filled rectangle.
	st.Focused.CursorLine = lipgloss.NewStyle().Background(composerBG)
	ta.SetStyles(st)
	_ = ta.Focus()

	m := Model{
		state:    initial,
		catalog:  catalog,
		agents:   make(map[string]domain.ActiveAgent),
		textarea: ta,
		updating: make(map[string]bool),
	}
	m.applyActive(active)
	return m
}

// Init satisfies tea.Model.
func (m Model) Init() tea.Cmd { return nil }

// State returns the model's current state.
func (m Model) State() domain.AppState { return m.state }

func (m *Model) applyActive(active []domain.ActiveAgent) {
	m.agents = make(map[string]domain.ActiveAgent, len(active))
	for _, aa := range active {
		m.agents[aa.Definition.ID] = aa
	}
}

func (m Model) canSend() bool {
	return m.state == domain.StateReady || m.state == domain.StateBroadcasting
}

func (m Model) handleEnter() (tea.Model, tea.Cmd) {
	switch command.Classify(m.textarea.Value()) {
	case command.Exit:
		return m, quitCmd()
	case command.Broadcast:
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

// handleClick routes a mouse click to the card under the cursor.
func (m Model) handleClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	if m.state == domain.StateUpdatingAgents {
		return m, nil
	}
	_, hits := m.cardRow()
	for _, h := range hits {
		if msg.Y == 0 && msg.X >= h.x && msg.X < h.x+h.width {
			return m.handleCardClick(h.agentID)
		}
	}
	return m, nil
}

// handleCardClick implements the card semantics: enable inactive, disable
// active (with two-click confirmation for working/blocked), reject closing
// the last active agent.
func (m Model) handleCardClick(agentID string) (tea.Model, tea.Cmd) {
	def, ok := m.catalog.ByID(agentID)
	if !ok {
		return m, nil
	}
	// Clicking another card cancels any pending arm.
	if m.armed != nil && m.armed.agentID != agentID {
		m.armed = nil
	}

	aa, active := m.agents[agentID]
	if !active {
		if m.updating[agentID] {
			return m, nil
		}
		m.beginMutation(agentID, true)
		return m, enableCmd(agentID)
	}

	if len(m.agents) <= 1 {
		m.footer = "至少保留一个活动 Agent"
		return m, nil
	}

	switch aa.Status {
	case domain.StatusWorking, domain.StatusBlocked:
		if m.armed != nil && m.armed.agentID == agentID {
			m.armed = nil
			m.beginMutation(agentID, false)
			return m, disableCmd(agentID)
		}
		m.armed = &armedState{agentID: agentID}
		m.footer = fmt.Sprintf("再次点击 %s 关闭", def.DisplayName())
		return m, tea.Tick(3*time.Second, func(t time.Time) tea.Msg {
			return ArmExpiredMsg{AgentID: agentID}
		})
	default:
		m.beginMutation(agentID, false)
		return m, disableCmd(agentID)
	}
}

func (m *Model) beginMutation(agentID string, enable bool) {
	if m.updating == nil {
		m.updating = make(map[string]bool)
	}
	m.updating[agentID] = true
	m.state = domain.StateUpdatingAgents
	verb := "关闭"
	if enable {
		verb = "启用"
	}
	m.footer = fmt.Sprintf("正在%s %s…", verb, labelOf(m.catalog, agentID))
}

// Update satisfies tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.Mod == tea.ModCtrl && msg.Code == 'c' {
			return m, quitCmd()
		}
		if msg.Mod == 0 && msg.Code == tea.KeyEnter {
			return m.handleEnter()
		}
		ta, cmd := m.textarea.Update(msg)
		m.textarea = ta
		return m, cmd

	case tea.MouseClickMsg:
		return m.handleClick(msg)

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(max(1, msg.Width-2))
		return m, nil

	case StateMsg:
		m.state = msg.State
		return m, nil

	case AgentStatusMsg:
		u := msg.Update
		if aa, ok := m.agents[u.AgentID]; ok && aa.Generation == u.Generation {
			aa.Status = u.Status
			m.agents[u.AgentID] = aa
		}
		return m, nil

	case BroadcastResultMsg:
		r := msg.Result
		m.last = &r
		if m.state == domain.StateBroadcasting {
			m.state = domain.StateReady
		}
		return m, nil

	case EnableAgentMsg:
		m.beginMutation(msg.AgentID, true)
		return m, nil

	case DisableAgentMsg:
		m.beginMutation(msg.AgentID, false)
		return m, nil

	case MutationResultMsg:
		m.updating = make(map[string]bool)
		m.armed = nil
		if msg.OK && msg.Active != nil {
			m.applyActive(msg.Active)
			m.footer = ""
		} else {
			verb := "启用"
			if !msg.Enable {
				verb = "关闭"
			}
			m.footer = fmt.Sprintf("%s %s 失败：%v；原 Agent 未变", labelOf(m.catalog, msg.AgentID), verb, msg.Err)
		}
		if m.state == domain.StateUpdatingAgents {
			m.state = domain.StateReady
		}
		return m, nil

	case ArmExpiredMsg:
		if m.armed != nil && m.armed.agentID == msg.AgentID {
			m.armed = nil
			m.footer = ""
		}
		return m, nil

	case ErrorMsg:
		m.state = domain.StateError
		m.err = msg.Err
		return m, nil
	}

	ta, cmd := m.textarea.Update(msg)
	m.textarea = ta
	return m, cmd
}

// View renders the fixed-height UI: control bar, composer block, footer.
func (m Model) View() tea.View {
	bar, _ := m.cardRow()
	lines := []string{
		bar,
		m.composerView(),
		m.footerLine(),
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m Model) composerView() string {
	w := m.width
	if w <= 0 {
		w = 80
	}
	content := m.textarea.View()
	contentRows := strings.Count(content, "\n") + 1
	// Herdr split panes give the TUI a PTY viewport two rows smaller than the
	// layout rect (divider rows). The view is bar + block + footer, so the
	// block has height-2 rows available. Drop padding bottom-first so the
	// footer never scrolls out of a short viewport.
	padTop, padBottom := 1, 1
	if h := m.height; h > 0 {
		switch avail := h - 2; {
		case contentRows+2 <= avail:
			padTop, padBottom = 1, 1
		case contentRows+1 <= avail:
			padTop, padBottom = 1, 0
		case contentRows <= avail:
			padTop, padBottom = 0, 0
		}
	}
	lines := make([]string, 0, padTop+contentRows+padBottom)
	padding := composerPaddingStyle().Render(strings.Repeat(" ", w))
	for range padTop {
		lines = append(lines, padding)
	}
	lines = append(lines, strings.Split(composerBlockStyle(w).Render(content), "\n")...)
	for range padBottom {
		lines = append(lines, padding)
	}
	return strings.Join(lines, "\n")
}

// footerLine merges help, transient messages, and the last broadcast result
// into a single line that never grows the view.
func (m Model) footerLine() string {
	var left string
	switch {
	case m.state == domain.StateError:
		if m.err != nil {
			left = "错误: " + m.err.Error()
		} else {
			left = "错误"
		}
	case len(m.updating) > 0:
		left = m.footer
	case m.armed != nil:
		left = m.footer
	case m.footer != "":
		left = m.footer
	default:
		left = "Enter 发送  Shift+Enter 换行  /exit 退出"
	}
	right := ""
	if m.last != nil {
		right = m.lastResultLine()
	}
	line := left
	if right != "" {
		line = line + "  " + right
	}
	return truncateCells(line, max(1, m.width))
}

func (m Model) lastResultLine() string {
	parts := []string{fmt.Sprintf("Last #%d", m.last.Sequence)}
	for _, r := range m.last.Results {
		label := labelOf(m.catalog, r.AgentID)
		if r.OK {
			parts = append(parts, label+" ✓")
		} else {
			parts = append(parts, label+" ✗ "+r.ErrCode)
		}
	}
	return strings.Join(parts, "  ")
}

func labelOf(catalog *domain.Catalog, agentID string) string {
	if catalog != nil {
		if d, ok := catalog.ByID(agentID); ok {
			return d.DisplayName()
		}
	}
	return agentID
}

func enableCmd(agentID string) tea.Cmd {
	return func() tea.Msg { return EnableAgentMsg{AgentID: agentID} }
}

func disableCmd(agentID string) tea.Cmd {
	return func() tea.Msg { return DisableAgentMsg{AgentID: agentID} }
}

func submitCmd(text string) tea.Cmd {
	return func() tea.Msg { return SubmitMsg{Text: text} }
}

func quitCmd() tea.Cmd {
	return func() tea.Msg { return QuitMsg{} }
}
