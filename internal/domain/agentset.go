package domain

import (
	"fmt"
)

// MaxActiveAgents is the maximum number of simultaneously active agents.
const MaxActiveAgents = 4

// MinActiveAgents is the minimum (the last active agent cannot be removed).
const MinActiveAgents = 1

// AgentSet is the dynamic set of active agents. Members are keyed by
// Definition ID; iteration and ordering always follow the catalog order.
type AgentSet struct {
	catalog *Catalog
	byID    map[string]ActiveAgent
}

// NewAgentSet returns an empty set ordered by the catalog.
func NewAgentSet(catalog *Catalog) *AgentSet {
	return &AgentSet{catalog: catalog, byID: make(map[string]ActiveAgent)}
}

// Len returns the number of active agents.
func (s *AgentSet) Len() int {
	if s == nil {
		return 0
	}
	return len(s.byID)
}

// Add inserts an instance for def. It rejects duplicates and a fifth member.
func (s *AgentSet) Add(def AgentDefinition) error {
	if _, dup := s.byID[def.ID]; dup {
		return fmt.Errorf("agent %q is already active", def.ID)
	}
	if len(s.byID) >= MaxActiveAgents {
		return fmt.Errorf("cannot activate more than %d agents", MaxActiveAgents)
	}
	s.byID[def.ID] = ActiveAgent{Definition: def}
	return nil
}

// Remove deletes the instance with the given Definition ID. Removing the last
// active agent is rejected.
func (s *AgentSet) Remove(agentID string) error {
	if _, ok := s.byID[agentID]; !ok {
		return fmt.Errorf("agent %q is not active", agentID)
	}
	if len(s.byID) <= MinActiveAgents {
		return fmt.Errorf("at least one active agent is required")
	}
	delete(s.byID, agentID)
	return nil
}

// ByID returns the active instance for agentID.
func (s *AgentSet) ByID(agentID string) (ActiveAgent, bool) {
	aa, ok := s.byID[agentID]
	return aa, ok
}

// ByPane returns the active instance whose pane is paneID.
func (s *AgentSet) ByPane(paneID string) (ActiveAgent, bool) {
	for _, aa := range s.byID {
		if aa.PaneID == paneID {
			return aa, true
		}
	}
	return ActiveAgent{}, false
}

// OrderedIDs returns the active Definition IDs in catalog order.
func (s *AgentSet) OrderedIDs() []string {
	out := make([]string, 0, len(s.byID))
	if s.catalog == nil {
		for id := range s.byID {
			out = append(out, id)
		}
		return out
	}
	for _, def := range s.catalog.Definitions {
		if _, ok := s.byID[def.ID]; ok {
			out = append(out, def.ID)
		}
	}
	return out
}

// Ordered returns the active instances in catalog order.
func (s *AgentSet) Ordered() []ActiveAgent {
	out := make([]ActiveAgent, 0, len(s.byID))
	for _, id := range s.OrderedIDs() {
		out = append(out, s.byID[id])
	}
	return out
}

// UpdateInstance replaces the stored instance for agentID (used when a pane
// or generation changes during enable).
func (s *AgentSet) UpdateInstance(aa ActiveAgent) {
	s.byID[aa.Definition.ID] = aa
}
