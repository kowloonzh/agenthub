package run

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/tui"
)

// appModel bridges the TUI's messages to the app orchestration.
type appModel struct {
	inner tui.Model
	app   *app.App
}

func (m appModel) Init() tea.Cmd { return m.inner.Init() }

func (m appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tui.SubmitMsg:
		if _, err := m.app.Submit(msg.Text); err != nil {
			return m, func() tea.Msg { return tui.ErrorMsg{Err: err} }
		}
		return m, func() tea.Msg { return tui.StateMsg{State: domain.StateBroadcasting} }

	case tui.EnableAgentMsg:
		agentID := msg.AgentID
		nm, _ := m.inner.Update(tui.StateMsg{State: domain.StateUpdatingAgents})
		m.inner = nm.(tui.Model)
		return m, func() tea.Msg {
			err := m.app.EnableAgent(context.Background(), agentID)
			active := m.app.ActiveAgents()
			if err != nil {
				active = nil
			}
			return tui.MutationResultMsg{AgentID: agentID, Enable: true, OK: err == nil, Err: err, Active: active}
		}

	case tui.DisableAgentMsg:
		agentID := msg.AgentID
		nm, _ := m.inner.Update(tui.StateMsg{State: domain.StateUpdatingAgents})
		m.inner = nm.(tui.Model)
		return m, func() tea.Msg {
			err := m.app.DisableAgent(context.Background(), agentID)
			active := m.app.ActiveAgents()
			if err != nil {
				active = nil
			}
			return tui.MutationResultMsg{AgentID: agentID, Enable: false, OK: err == nil, Err: err, Active: active}
		}

	case tui.QuitMsg:
		return m, func() tea.Msg {
			_ = m.app.Shutdown()
			return tea.QuitMsg{}
		}

	default:
		nm, cmd := m.inner.Update(msg)
		m.inner = nm.(tui.Model)
		return m, cmd
	}
}

func (m appModel) View() tea.View { return m.inner.View() }
