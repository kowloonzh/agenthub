package domain

import (
	"fmt"
	"time"
)

// AgentDefinition is a static candidate from the configuration file. It
// describes how an agent can be started; it does not imply a running process.
type AgentDefinition struct {
	ID      string
	Label   string
	Kind    string
	Args    []string
	Timeout time.Duration
}

// DisplayName returns the label, falling back to the ID.
func (d AgentDefinition) DisplayName() string {
	if d.Label != "" {
		return d.Label
	}
	return d.ID
}

// Catalog is the ordered set of all AgentDefinitions. Order is preserved for
// initial slot selection and the /agents picker; ByID is a lookup index.
type Catalog struct {
	Definitions []AgentDefinition
	byID        map[string]int
}

// NewCatalog indexes defs by ID, rejecting duplicates.
func NewCatalog(defs []AgentDefinition) (*Catalog, error) {
	c := &Catalog{
		Definitions: append([]AgentDefinition(nil), defs...),
		byID:        make(map[string]int, len(defs)),
	}
	for i, d := range c.Definitions {
		if _, dup := c.byID[d.ID]; dup {
			return nil, fmt.Errorf("duplicate agent id %q", d.ID)
		}
		c.byID[d.ID] = i
	}
	return c, nil
}

// Len returns the number of definitions.
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.Definitions)
}

// ByID returns the definition for id.
func (c *Catalog) ByID(id string) (AgentDefinition, bool) {
	if c == nil {
		return AgentDefinition{}, false
	}
	i, ok := c.byID[id]
	if !ok {
		return AgentDefinition{}, false
	}
	return c.Definitions[i], true
}

// IndexOf returns the position of id in the catalog, or -1.
func (c *Catalog) IndexOf(id string) int {
	if c == nil {
		return -1
	}
	i, ok := c.byID[id]
	if !ok {
		return -1
	}
	return i
}
