package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const twoAgent = `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`

func TestDiscoverPathExplicitExists(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "my.toml")
	writeFile(t, p, twoAgent)
	got, ok := discoverPath(p, filepath.Join(dir, "home"))
	if !ok || got != p {
		t.Fatalf("discoverPath = %q, %v; want %q, true", got, ok, p)
	}
}

func TestDiscoverPathHomeAgentHubPriority(t *testing.T) {
	dir := t.TempDir()
	preferred := filepath.Join(dir, "home", ".agenthub", "config.toml")
	xdg := filepath.Join(dir, "xdg", "agenthub", "config.toml")
	legacy := filepath.Join(dir, "home", ".config", "agenthub", "config.toml")
	writeFile(t, preferred, twoAgent)
	writeFile(t, xdg, twoAgent)
	writeFile(t, legacy, twoAgent)
	got, ok := discoverPath("", filepath.Join(dir, "home"))
	if !ok || got != preferred {
		t.Fatalf("discoverPath = %q, %v; want ~/.agenthub %q", got, ok, preferred)
	}
}

func TestDiscoverPathDoesNotUseOldLocations(t *testing.T) {
	dir := t.TempDir()
	xdg := filepath.Join(dir, "xdg", "agenthub", "config.toml")
	legacy := filepath.Join(dir, "home", ".config", "agenthub", "config.toml")
	writeFile(t, xdg, twoAgent)
	writeFile(t, legacy, twoAgent)
	got, ok := discoverPath("", filepath.Join(dir, "home"))
	if ok {
		t.Fatalf("discoverPath = %q, %v; old XDG/legacy locations must not be discovered", got, ok)
	}
}

func TestDiscoverPathNoneUsesBuiltin(t *testing.T) {
	dir := t.TempDir()
	got, ok := discoverPath("", filepath.Join(dir, "home"))
	if ok {
		t.Fatalf("discoverPath = %q, expected no discovery", got)
	}
}

func TestLoadHomeAgentHubConfig(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	preferred := filepath.Join(home, ".agenthub", "config.toml")
	writeFile(t, preferred, twoAgent)

	c, err := loadWithHome("", home)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != preferred {
		t.Fatalf("source = %q", c.Source)
	}
	if c.Catalog.Len() != 2 {
		t.Fatalf("agents = %d", c.Catalog.Len())
	}
}

func TestLoadFallsBackToBuiltinWhenNothingDiscovered(t *testing.T) {
	dir := t.TempDir()
	c, err := loadWithHome("", filepath.Join(dir, "home"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != "builtin" {
		t.Fatalf("source = %q, want builtin", c.Source)
	}
}

func TestLoadUsesExplicitOverDiscovery(t *testing.T) {
	dir := t.TempDir()
	explicit := filepath.Join(dir, "explicit.toml")
	writeFile(t, explicit, twoAgent)
	writeFile(t, filepath.Join(dir, "home", ".agenthub", "config.toml"), twoAgent)

	c, err := loadWithHome(explicit, filepath.Join(dir, "home"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != explicit {
		t.Fatalf("source = %q, want explicit %q", c.Source, explicit)
	}
}

func TestLoadDiscoveredInvalidConfigFailsNoFallback(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "home", ".agenthub", "config.toml"), definitionsConfig(65))

	_, err := loadWithHome("", filepath.Join(dir, "home"))
	if err == nil {
		t.Fatal("expected error for invalid discovered config (no silent fallback)")
	}
}
