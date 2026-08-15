package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/domain"
)

func enter() tea.KeyPressMsg    { return tea.KeyPressMsg{Code: tea.KeyEnter} }
func shiftEnter() tea.KeyPressMsg {
	return tea.KeyPressMsg{Mod: tea.ModShift, Code: tea.KeyEnter}
}
func ctrlC() tea.KeyPressMsg { return tea.KeyPressMsg{Mod: tea.ModCtrl, Code: 'c'} }

func do(m Model, msg tea.Msg) (Model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func msgText(cmd tea.Cmd) (string, bool) {
	if cmd == nil {
		return "", false
	}
	s, ok := cmd().(SubmitMsg)
	if !ok {
		return "", false
	}
	return s.Text, true
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(QuitMsg)
	return ok
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in   string
		want InputAction
	}{
		{"", ActionNone},
		{"   ", ActionNone},
		{"\t\n", ActionNone},
		{"/exit", ActionExit},
		{"  /exit  ", ActionExit},
		{"/exit now", ActionSubmit},
		{"hello", ActionSubmit},
		{"/exit\n", ActionExit},
	}
	for _, tc := range cases {
		if got := Classify(tc.in); got != tc.want {
			t.Fatalf("Classify(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestEnterProducesSubmitAndClears(t *testing.T) {
	m := New(domain.StateReady)
	m.textarea.SetValue("hello world")

	m, cmd := do(m, enter())

	text, ok := msgText(cmd)
	if !ok {
		t.Fatalf("expected submit command, got %v", cmd)
	}
	if text != "hello world" {
		t.Fatalf("submit text = %q", text)
	}
	if m.textarea.Value() != "" {
		t.Fatalf("textarea not cleared: %q", m.textarea.Value())
	}
}

func TestEnterInStartingDoesNotSend(t *testing.T) {
	m := New(domain.StateAgentsStarting)
	m.textarea.SetValue("hello")

	m, cmd := do(m, enter())

	if cmd != nil {
		t.Fatalf("expected no command in starting state, got %v", cmd)
	}
	if m.textarea.Value() != "hello" {
		t.Fatalf("input should be preserved, got %q", m.textarea.Value())
	}
}

func TestShiftEnterInsertsNewlineNotSubmit(t *testing.T) {
	m := New(domain.StateReady)
	m.textarea.SetValue("hello")

	m, cmd := do(m, shiftEnter())

	if _, ok := msgText(cmd); ok {
		t.Fatal("shift+enter must not produce a submit command")
	}
	if isQuit(cmd) {
		t.Fatal("shift+enter must not quit")
	}
	if !strings.Contains(m.textarea.Value(), "\n") {
		t.Fatalf("shift+enter should insert newline, value = %q", m.textarea.Value())
	}
}

func TestExitCommandQuits(t *testing.T) {
	for _, v := range []string{"/exit", "  /exit  ", "/exit\n"} {
		m := New(domain.StateReady)
		m.textarea.SetValue(v)
		m, cmd := do(m, enter())
		if !isQuit(cmd) {
			t.Fatalf("input %q should quit", v)
		}
	}
}

func TestExitAnythingSubmits(t *testing.T) {
	m := New(domain.StateReady)
	m.textarea.SetValue("/exit now")

	m, cmd := do(m, enter())

	text, ok := msgText(cmd)
	if !ok {
		t.Fatalf("expected submit command for /exit anything, got %v", cmd)
	}
	if text != "/exit now" {
		t.Fatalf("submit text = %q", text)
	}
}

func TestCtrlCQuits(t *testing.T) {
	m := New(domain.StateReady)
	m, cmd := do(m, ctrlC())
	if !isQuit(cmd) {
		t.Fatalf("ctrl+c should quit")
	}
}

func TestPartialFailureRendered(t *testing.T) {
	m := New(domain.StateReady)
	m, _ = do(m, BroadcastResultMsg{Result: domain.BroadcastResult{
		Sequence: 12,
		Results: []domain.TargetResult{
			{Target: "ah_abc_codex", OK: true},
			{Target: "ah_abc_claude", OK: false, ErrCode: "agent_prompt_stalled"},
		},
	}})

	view := m.View().Content
	if !strings.Contains(view, "Codex ✓") {
		t.Fatalf("view missing codex success: %q", view)
	}
	if !strings.Contains(view, "Claude ✗ agent_prompt_stalled") {
		t.Fatalf("view missing claude failure: %q", view)
	}
}

func TestViewSmallWidthNoPanic(t *testing.T) {
	for _, w := range []int{0, 1, 2, 5} {
		m := New(domain.StateReady)
		m, _ = do(m, tea.WindowSizeMsg{Width: w, Height: 5})
		_ = m.View() // must not panic
	}
}

func TestErrorStateRendered(t *testing.T) {
	m := New(domain.StateReady)
	m, _ = do(m, ErrorMsg{Err: nil})
	_ = m.View() // must not panic
}
