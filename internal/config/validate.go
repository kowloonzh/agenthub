package config

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/kowloonzh/agenthub/internal/domain"
)

// rawConfig is the TOML wire shape. Strict decoding rejects unknown fields.
type rawConfig struct {
	Version        int        `toml:"version"`
	InitialAgents  []string   `toml:"initial_agents"`
	StartupTimeout string     `toml:"startup_timeout"`
	PromptTimeout  string     `toml:"prompt_timeout"`
	Agents         []rawAgent `toml:"agents"`
}

type rawAgent struct {
	ID      string   `toml:"id"`
	Label   string   `toml:"label"`
	Kind    string   `toml:"kind"`
	Args    []string `toml:"args"`
	Timeout string   `toml:"timeout"`
}

// parseAndValidate strictly parses content and returns a validated Config, or
// a field-level error mentioning the config path.
func parseAndValidate(path string, content []byte) (*Config, error) {
	dec := toml.NewDecoder(bytes.NewReader(content))
	dec.DisallowUnknownFields()
	var raw rawConfig
	if err := dec.Decode(&raw); err != nil {
		var strictErr *toml.StrictMissingError
		if errors.As(err, &strictErr) {
			keys := make([]string, 0, len(strictErr.Errors))
			for _, e := range strictErr.Errors {
				keys = append(keys, strings.Join(e.Key(), "."))
			}
			return nil, fmt.Errorf("invalid config %s: unknown field(s): %s", path, strings.Join(keys, ", "))
		}
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	cfg, err := validate(path, &raw)
	if err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, nil
}

// validate checks every rule in technical-design-v2.md section 6.3.
func validate(source string, raw *rawConfig) (*Config, error) {
	if raw.Version != 1 {
		return nil, fmt.Errorf("version: must equal 1, got %d", raw.Version)
	}
	if len(raw.Agents) < 1 {
		return nil, fmt.Errorf("agents: at least one agent definition required, got %d", len(raw.Agents))
	}
	if len(raw.Agents) > MaxAgentDefinitions {
		return nil, fmt.Errorf("agents: too many agents (%d, max %d)", len(raw.Agents), MaxAgentDefinitions)
	}

	startup, err := parseDurationField("startup_timeout", raw.StartupTimeout, StartupTimeout)
	if err != nil {
		return nil, err
	}
	prompt, err := parseDurationField("prompt_timeout", raw.PromptTimeout, PromptTimeout)
	if err != nil {
		return nil, err
	}

	defs := make([]domain.AgentDefinition, 0, len(raw.Agents))
	seen := make(map[string]int, len(raw.Agents))
	catalogIDs := seen
	for i, a := range raw.Agents {
		def, err := validateAgent(i, a, startup)
		if err != nil {
			return nil, err
		}
		if j, dup := seen[def.ID]; dup {
			return nil, fmt.Errorf("agents[%d].id: duplicate id %q (first defined at agents[%d])", i, def.ID, j)
		}
		seen[def.ID] = i
		defs = append(defs, def)
	}

	initial := make([]string, 0, len(raw.InitialAgents))
	switch len(raw.InitialAgents) {
	case 0:
		// Default: one definition starts alone; two or more start the first
		// two (v1-compatible).
		n := DefaultInitialCount
		if len(defs) < n {
			n = len(defs)
		}
		for i := 0; i < n; i++ {
			initial = append(initial, defs[i].ID)
		}
	default:
		if len(raw.InitialAgents) > MaxInitialAgents {
			return nil, fmt.Errorf("initial_agents: must contain at most %d agent ids, got %d", MaxInitialAgents, len(raw.InitialAgents))
		}
		seen := make(map[string]bool, len(raw.InitialAgents))
		for _, id := range raw.InitialAgents {
			if _, ok := catalogIDs[id]; !ok {
				return nil, fmt.Errorf("initial_agents: %q is not a defined agent id", id)
			}
			if seen[id] {
				return nil, fmt.Errorf("initial_agents: duplicate id %q", id)
			}
			seen[id] = true
			initial = append(initial, id)
		}
	}

	cat, err := domain.NewCatalog(defs)
	if err != nil {
		return nil, err
	}
	return &Config{
		Version:        1,
		Source:         source,
		InitialAgents:  initial,
		StartupTimeout: startup,
		PromptTimeout:  prompt,
		Catalog:        cat,
	}, nil
}

// validateAgent validates one [[agents]] entry, defaulting the label to the
// ID and the timeout to the global startup timeout.
func validateAgent(i int, a rawAgent, startup time.Duration) (domain.AgentDefinition, error) {
	bad := func(field, msg string) (domain.AgentDefinition, error) {
		return domain.AgentDefinition{}, fmt.Errorf("agents[%d].%s: %s", i, field, msg)
	}
	if a.ID == "" {
		return bad("id", "must not be empty")
	}
	if len(a.ID) > MaxIDLen {
		return bad("id", fmt.Sprintf("length %d exceeds max %d", len(a.ID), MaxIDLen))
	}
	if !validID(a.ID) {
		return bad("id", fmt.Sprintf("invalid id %q (must match [a-zA-Z0-9][a-zA-Z0-9_-]*)", a.ID))
	}
	label := a.Label
	if label == "" {
		label = a.ID
	}
	if len(label) > MaxLabelLen {
		return bad("label", fmt.Sprintf("length %d exceeds max %d", len(label), MaxLabelLen))
	}
	if a.Kind == "" {
		return bad("kind", "must not be empty")
	}
	if len(a.Kind) > MaxKindLen {
		return bad("kind", fmt.Sprintf("length %d exceeds max %d", len(a.Kind), MaxKindLen))
	}

	totalArgs := 0
	for j, arg := range a.Args {
		if len(arg) > MaxArgLen {
			return bad("args", fmt.Sprintf("argument %d length %d exceeds max %d", j, len(arg), MaxArgLen))
		}
		totalArgs += len(arg)
	}
	if len(a.Args) > MaxArgsPerAgent {
		return bad("args", fmt.Sprintf("argument count %d exceeds max %d", len(a.Args), MaxArgsPerAgent))
	}
	if totalArgs > MaxTotalArgsBytes {
		return bad("args", fmt.Sprintf("total argument size %d exceeds max %d", totalArgs, MaxTotalArgsBytes))
	}

	timeout, err := parseDurationField("timeout", a.Timeout, startup)
	if err != nil {
		return domain.AgentDefinition{}, fmt.Errorf("agents[%d].%w", i, err)
	}
	return domain.AgentDefinition{
		ID:      a.ID,
		Label:   label,
		Kind:    a.Kind,
		Args:    append([]string(nil), a.Args...),
		Timeout: timeout,
	}, nil
}

func parseDurationField(field, s string, def time.Duration) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid duration %q", field, s)
	}
	if d < MinTimeout || d > MaxTimeout {
		return 0, fmt.Errorf("%s: must be between %s and %s, got %s", field, MinTimeout, MaxTimeout, d)
	}
	return d, nil
}

func validID(s string) bool {
	if s == "" {
		return false
	}
	first := s[0]
	if !isAlphaNum(first) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !isAlphaNum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func isAlphaNum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
