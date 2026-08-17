package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// discoverPath resolves the config path following the priority order:
// explicit --config, then $HOME/.agenthub/config.toml. It returns ok=false
// when nothing exists and the builtin default should be used.
func discoverPath(explicit, home string) (path string, ok bool) {
	if explicit != "" {
		return explicit, true
	}
	var candidates []string
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".agenthub", "config.toml"))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

// Load resolves and validates the effective configuration. explicitPath is
// the --config value ("" when absent). An explicitly named file that is
// missing, and any discovered file that fails to parse or validate, both
// fail hard; only the absence of any discovered config falls back to builtin.
func Load(explicitPath string) (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return loadWithHome(explicitPath, home)
}

// loadWithHome is the testable core of Load.
func loadWithHome(explicitPath, home string) (*Config, error) {
	path, ok := discoverPath(explicitPath, home)
	if !ok {
		return builtinConfig(), nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if len(content) > MaxConfigSize {
		return nil, fmt.Errorf("invalid config %s: file exceeds %d bytes", path, MaxConfigSize)
	}
	return parseAndValidate(path, content)
}
