package domain

import (
	"testing"
	"time"
)

func def(id, label, kind string, args ...string) AgentDefinition {
	return AgentDefinition{
		ID:      id,
		Label:   label,
		Kind:    kind,
		Args:    append([]string(nil), args...),
		Timeout: 30 * time.Second,
	}
}

func TestCatalogPreservesOrderAndLooksUpByID(t *testing.T) {
	defs := []AgentDefinition{
		def("codex", "Codex", "codex"),
		def("claude", "Claude", "claude"),
		def("codex-deepseek", "codex-deepseek", "codex", "--profile", "deepseek"),
		def("pi", "pi", "pi"),
	}

	c, err := NewCatalog(defs)
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != 4 {
		t.Fatalf("Len = %d, want 4", c.Len())
	}
	wantOrder := []string{"codex", "claude", "codex-deepseek", "pi"}
	for i, id := range wantOrder {
		got := c.Definitions[i]
		if got.ID != id {
			t.Fatalf("definitions[%d].ID = %q, want %q", i, got.ID, id)
		}
	}
	pi, ok := c.ByID("pi")
	if !ok {
		t.Fatal("ByID(pi) not found")
	}
	if pi.Kind != "pi" || len(pi.Args) != 0 {
		t.Fatalf("pi = %+v", pi)
	}
	ds, ok := c.ByID("codex-deepseek")
	if !ok {
		t.Fatal("ByID(codex-deepseek) not found")
	}
	if ds.Kind != "codex" || len(ds.Args) != 2 || ds.Args[0] != "--profile" || ds.Args[1] != "deepseek" {
		t.Fatalf("codex-deepseek = %+v", ds)
	}
	if _, ok := c.ByID("missing"); ok {
		t.Fatal("ByID(missing) should not be found")
	}
}

func TestCatalogRejectsDuplicateIDs(t *testing.T) {
	defs := []AgentDefinition{def("codex", "", "codex"), def("codex", "", "claude")}
	if _, err := NewCatalog(defs); err == nil {
		t.Fatal("expected duplicate id error")
	}
}

func TestCatalogIndexOf(t *testing.T) {
	c, err := NewCatalog([]AgentDefinition{def("a", "", "codex"), def("b", "", "claude")})
	if err != nil {
		t.Fatal(err)
	}
	if c.IndexOf("a") != 0 || c.IndexOf("b") != 1 || c.IndexOf("zzz") != -1 {
		t.Fatalf("IndexOf = %d,%d,%d", c.IndexOf("a"), c.IndexOf("b"), c.IndexOf("zzz"))
	}
}

func TestDisplayNameFallsBackToID(t *testing.T) {
	if got := def("codex", "", "codex").DisplayName(); got != "codex" {
		t.Fatalf("DisplayName = %q", got)
	}
	if got := def("codex", "Codex", "codex").DisplayName(); got != "Codex" {
		t.Fatalf("DisplayName = %q", got)
	}
}
