package agents

import (
	"encoding/json"
	"testing"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

func TestStatusFromHerdr(t *testing.T) {
	cases := []struct {
		in   herdr.AgentStatus
		want domain.AgentStatus
	}{
		{herdr.AgentIdle, domain.StatusIdle},
		{herdr.AgentWorking, domain.StatusWorking},
		{herdr.AgentBlocked, domain.StatusBlocked},
		{herdr.AgentDone, domain.StatusDone},
		{herdr.AgentUnknown, domain.StatusUnknown},
		{"unexpected", domain.StatusUnknown},
	}
	for _, c := range cases {
		if got := StatusFromHerdr(c.in); got != c.want {
			t.Errorf("StatusFromHerdr(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func event(t *testing.T, name string, data any) herdr.Event {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return herdr.Event{Event: name, Data: raw}
}

func TestStatusFromEventStatusChanged(t *testing.T) {
	ev := event(t, "pane_agent_status_changed", map[string]any{
		"pane_id":      "w1:p2",
		"agent_status": "working",
	})
	pane, status, terminal, ok := StatusFromEvent(ev)
	if !ok || pane != "w1:p2" || status != domain.StatusWorking || terminal {
		t.Fatalf("got %q %q %v %v", pane, status, terminal, ok)
	}
}

func TestStatusFromEventClosedIsTerminal(t *testing.T) {
	for _, name := range []string{"pane_closed", "pane_exited"} {
		ev := event(t, name, map[string]any{"pane_id": "w1:p2"})
		pane, status, terminal, ok := StatusFromEvent(ev)
		if !ok || pane != "w1:p2" || status != domain.StatusUnavailable || !terminal {
			t.Fatalf("%s: got %q %q %v %v", name, pane, status, terminal, ok)
		}
	}
}

func TestStatusFromEventUnrelatedIgnored(t *testing.T) {
	ev := event(t, "pane_focused", map[string]any{"pane_id": "w1:p2"})
	if _, _, _, ok := StatusFromEvent(ev); ok {
		t.Fatal("unrelated event must be ignored")
	}
	ev = event(t, "pane_agent_status_changed", map[string]any{"agent_status": "idle"})
	if _, _, _, ok := StatusFromEvent(ev); ok {
		t.Fatal("event without pane id must be ignored")
	}
}
