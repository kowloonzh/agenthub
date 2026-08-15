package agents

import (
	"encoding/json"
	"testing"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

func TestStatusFromHerdrMapping(t *testing.T) {
	cases := []struct {
		in   herdr.AgentStatus
		want domain.AgentStatus
	}{
		{herdr.AgentIdle, domain.StatusIdle},
		{herdr.AgentWorking, domain.StatusWorking},
		{herdr.AgentBlocked, domain.StatusBlocked},
		{herdr.AgentDone, domain.StatusDone},
		{herdr.AgentStatus("bogus"), domain.StatusUnknown},
		{herdr.AgentStatus(""), domain.StatusUnknown},
	}
	for _, tc := range cases {
		if got := StatusFromHerdr(tc.in); got != tc.want {
			t.Fatalf("StatusFromHerdr(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStaleUpdateIgnored(t *testing.T) {
	tr := NewTracker(nil)
	tr.Update("p1", domain.StatusWorking, 5)
	tr.Update("p1", domain.StatusIdle, 3) // stale, ignored
	if s, _ := tr.Get("p1"); s != domain.StatusWorking {
		t.Fatalf("status = %q, want working (stale update must be ignored)", s)
	}
	tr.Update("p1", domain.StatusDone, 7)
	if s, _ := tr.Get("p1"); s != domain.StatusDone {
		t.Fatalf("status = %q, want done", s)
	}
}

func TestUnavailableIsTerminalAndOtherUnaffected(t *testing.T) {
	tr := NewTracker(map[string]domain.AgentStatus{
		"p1": domain.StatusWorking,
		"p2": domain.StatusIdle,
	})
	tr.MarkUnavailable("p1")
	tr.Update("p1", domain.StatusWorking, 100) // must be ignored
	if s, _ := tr.Get("p1"); s != domain.StatusUnavailable {
		t.Fatalf("p1 = %q, want unavailable", s)
	}
	if s, _ := tr.Get("p2"); s != domain.StatusIdle {
		t.Fatalf("p2 = %q, want idle (must be unaffected)", s)
	}
}

func TestApplyEventStatusChanged(t *testing.T) {
	tr := NewTracker(nil)
	ApplyEvent(tr, herdr.Event{
		Event: "pane_agent_status_changed",
		Data:  json.RawMessage(`{"pane_id":"p1","workspace_id":"w1","agent_status":"working"}`),
	})
	if s, _ := tr.Get("p1"); s != domain.StatusWorking {
		t.Fatalf("status = %q, want working", s)
	}
}

func TestApplyEventClosedMarksUnavailable(t *testing.T) {
	tr := NewTracker(map[string]domain.AgentStatus{"p1": domain.StatusWorking})
	ApplyEvent(tr, herdr.Event{
		Event: "pane_closed",
		Data:  json.RawMessage(`{"pane_id":"p1","workspace_id":"w1"}`),
	})
	if s, _ := tr.Get("p1"); s != domain.StatusUnavailable {
		t.Fatalf("status = %q, want unavailable", s)
	}
}
