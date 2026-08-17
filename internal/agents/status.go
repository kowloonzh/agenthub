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

// AgentStatusStore tracks the latest display status per agent instance.
// Updates whose generation is older than the recorded one are ignored, and
// "unavailable" is terminal for a given generation (a later generation can
// recover).
type AgentStatusStore struct {
	mu     sync.Mutex
	status map[string]domain.AgentStatusUpdate
}

// NewAgentStatusStore returns an empty store.
func NewAgentStatusStore() *AgentStatusStore {
	return &AgentStatusStore{status: make(map[string]domain.AgentStatusUpdate)}
}

// Update records a status change if it is newer than the current one for the
// agent and the agent is not terminal at that generation.
func (s *AgentStatusStore) Update(u domain.AgentStatusUpdate) {
	if u.AgentID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.status[u.AgentID]
	if ok && u.Generation < cur.Generation {
		return
	}
	if ok && u.Generation == cur.Generation && cur.Status == domain.StatusUnavailable {
		return
	}
	s.status[u.AgentID] = u
}

// Get returns the recorded update for an agent.
func (s *AgentStatusStore) Get(agentID string) (domain.AgentStatusUpdate, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.status[agentID]
	return u, ok
}

// Snapshot returns a copy of all recorded updates.
func (s *AgentStatusStore) Snapshot() []domain.AgentStatusUpdate {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.AgentStatusUpdate, 0, len(s.status))
	for _, u := range s.status {
		out = append(out, u)
	}
	return out
}

// ApplyEvent maps a subscription event onto the store. Pane identity is
// resolved by the caller into a SlotStatusUpdate; this function only decodes
// the raw event into the domain status.
func StatusFromEvent(ev herdr.Event) (paneID string, status domain.AgentStatus, terminal bool, ok bool) {
	switch ev.Event {
	case "pane_agent_status_changed":
		var d struct {
			PaneID      string            `json:"pane_id"`
			AgentStatus herdr.AgentStatus `json:"agent_status"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.PaneID == "" {
			return "", "", false, false
		}
		return d.PaneID, StatusFromHerdr(d.AgentStatus), false, true
	case "pane_exited", "pane_closed":
		var d struct {
			PaneID string `json:"pane_id"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.PaneID == "" {
			return "", "", false, false
		}
		return d.PaneID, domain.StatusUnavailable, true, true
	}
	return "", "", false, false
}
