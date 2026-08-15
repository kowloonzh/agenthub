package agents

import (
	"encoding/json"
	"sync"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

// StatusFromHerdr maps a Herdr agent status to the domain status.
func StatusFromHerdr(s herdr.AgentStatus) domain.AgentStatus {
	switch s {
	case herdr.AgentIdle:
		return domain.StatusIdle
	case herdr.AgentWorking:
		return domain.StatusWorking
	case herdr.AgentBlocked:
		return domain.StatusBlocked
	case herdr.AgentDone:
		return domain.StatusDone
	default:
		return domain.StatusUnknown
	}
}

// Tracker maintains per-pane display status. Status updates carry a sequence
// so that a stale (lower-sequence) update never overwrites a newer one, and an
// "unavailable" state (pane exited/closed) is terminal.
type Tracker struct {
	mu     sync.Mutex
	status map[string]domain.AgentStatus
	seq    map[string]uint64
}

// NewTracker returns a tracker seeded with the given initial statuses.
func NewTracker(initial map[string]domain.AgentStatus) *Tracker {
	t := &Tracker{
		status: make(map[string]domain.AgentStatus, len(initial)),
		seq:    make(map[string]uint64, len(initial)),
	}
	for k, v := range initial {
		t.status[k] = v
	}
	return t
}

// Update sets the status for a pane if seq is not older than the current one
// and the pane is not already unavailable.
func (t *Tracker) Update(paneID string, status domain.AgentStatus, seq uint64) {
	if paneID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status[paneID] == domain.StatusUnavailable {
		return
	}
	if seq < t.seq[paneID] {
		return
	}
	t.seq[paneID] = seq
	t.status[paneID] = status
}

// MarkUnavailable marks a pane as unavailable (terminal).
func (t *Tracker) MarkUnavailable(paneID string) {
	if paneID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status[paneID] = domain.StatusUnavailable
	t.seq[paneID] = ^uint64(0)
}

// Get returns the status for a pane and whether it is known.
func (t *Tracker) Get(paneID string) (domain.AgentStatus, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.status[paneID]
	return s, ok
}

// Snapshot returns a copy of all known statuses.
func (t *Tracker) Snapshot() map[string]domain.AgentStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]domain.AgentStatus, len(t.status))
	for k, v := range t.status {
		out[k] = v
	}
	return out
}

// ApplyEvent maps a subscription event onto the tracker.
func ApplyEvent(t *Tracker, ev herdr.Event) {
	switch ev.Event {
	case "pane_agent_status_changed":
		var d struct {
			PaneID      string             `json:"pane_id"`
			AgentStatus herdr.AgentStatus  `json:"agent_status"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.PaneID == "" {
			return
		}
		t.Update(d.PaneID, StatusFromHerdr(d.AgentStatus), 0)
	case "pane_exited", "pane_closed":
		var d struct {
			PaneID string `json:"pane_id"`
		}
		if json.Unmarshal(ev.Data, &d) == nil && d.PaneID != "" {
			t.MarkUnavailable(d.PaneID)
		}
	case "pane_agent_detected":
		var d struct {
			PaneID string `json:"pane_id"`
		}
		if json.Unmarshal(ev.Data, &d) == nil && d.PaneID != "" {
			// Detection means the agent is running; leave status as-is unless unknown.
			if s, ok := t.Get(d.PaneID); !ok || s == domain.StatusUnknown {
				t.Update(d.PaneID, domain.StatusUnknown, 0)
			}
		}
	}
}
