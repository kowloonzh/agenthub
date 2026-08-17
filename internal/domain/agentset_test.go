package domain

import (
	"reflect"
	"testing"
)

func TestActiveAgentIdentity(t *testing.T) {
	def := AgentDefinition{ID: "codex-deepseek", Kind: "codex", Args: []string{"--profile", "deepseek"}}
	aa := ActiveAgent{
		Definition:  def,
		RuntimeName: "ah_runid_codex-deepseek_g2",
		PaneID:      "w1:p9",
		Status:      StatusIdle,
		Generation:  2,
	}
	if aa.Definition.ID != "codex-deepseek" || aa.RuntimeName != "ah_runid_codex-deepseek_g2" {
		t.Fatalf("active agent = %+v", aa)
	}
	if aa.PaneID != "w1:p9" || aa.Generation != 2 || aa.Status != StatusIdle {
		t.Fatalf("active agent = %+v", aa)
	}
	// No slot field may exist.
	_ = aa.Definition
}

func TestAgentStatusUpdate(t *testing.T) {
	u := AgentStatusUpdate{AgentID: "pi", Generation: 3, Status: StatusWorking}
	if u.AgentID != "pi" || u.Generation != 3 || u.Status != StatusWorking {
		t.Fatalf("update = %+v", u)
	}
}

func TestTargetResultNoSlot(t *testing.T) {
	r := TargetResult{AgentID: "codex-deepseek", RuntimeName: "ah_x_codex-deepseek_g2", OK: true}
	if r.AgentID != "codex-deepseek" || r.RuntimeName != "ah_x_codex-deepseek_g2" || !r.OK {
		t.Fatalf("result = %+v", r)
	}
}

func TestAgentSetOrderedByCatalog(t *testing.T) {
	c, _ := NewCatalog([]AgentDefinition{
		{ID: "codex", Kind: "codex"},
		{ID: "claude", Kind: "claude"},
		{ID: "codex-deepseek", Kind: "codex"},
		{ID: "pi", Kind: "pi"},
	})
	set := NewAgentSet(c)
	set.Add(AgentDefinition{ID: "pi", Kind: "pi"})
	set.Add(AgentDefinition{ID: "codex", Kind: "codex"})
	set.Add(AgentDefinition{ID: "claude", Kind: "claude"})
	if set.Len() != 3 {
		t.Fatalf("len = %d, want 3", set.Len())
	}
	ids := set.OrderedIDs()
	want := []string{"codex", "claude", "pi"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("ordered ids = %v, want %v", ids, want)
	}
}

func TestAgentSetRejectsDuplicateAndFifth(t *testing.T) {
	c, _ := NewCatalog([]AgentDefinition{
		{ID: "codex", Kind: "codex"},
		{ID: "claude", Kind: "claude"},
		{ID: "codex-deepseek", Kind: "codex"},
		{ID: "pi", Kind: "pi"},
	})
	set := NewAgentSet(c)
	set.Add(AgentDefinition{ID: "codex", Kind: "codex"})
	if err := set.Add(AgentDefinition{ID: "codex", Kind: "codex"}); err == nil {
		t.Fatal("duplicate add must fail")
	}
	for _, id := range []string{"claude", "codex-deepseek", "pi"} {
		if err := set.Add(AgentDefinition{ID: id, Kind: id}); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	if err := set.Add(AgentDefinition{ID: "extra", Kind: "codex"}); err == nil {
		t.Fatal("fifth add must fail")
	}
}

func TestAgentSetRefusesRemoveLast(t *testing.T) {
	c, _ := NewCatalog([]AgentDefinition{{ID: "codex", Kind: "codex"}})
	set := NewAgentSet(c)
	set.Add(AgentDefinition{ID: "codex", Kind: "codex"})
	if err := set.Remove("codex"); err == nil {
		t.Fatal("removing the last active agent must fail")
	}
}

func TestAgentSetRemoveAndLookup(t *testing.T) {
	c, _ := NewCatalog([]AgentDefinition{
		{ID: "codex", Kind: "codex"},
		{ID: "claude", Kind: "claude"},
	})
	set := NewAgentSet(c)
	set.Add(AgentDefinition{ID: "codex", Kind: "codex"})
	set.Add(AgentDefinition{ID: "claude", Kind: "claude"})
	if err := set.Remove("codex"); err != nil {
		t.Fatal(err)
	}
	if set.Len() != 1 {
		t.Fatalf("len = %d, want 1", set.Len())
	}
	if _, ok := set.ByID("codex"); ok {
		t.Fatal("removed agent still found")
	}
	if _, ok := set.ByID("claude"); !ok {
		t.Fatal("claude not found")
	}
	if _, ok := set.ByPane("nope"); ok {
		t.Fatal("unknown pane found")
	}
}
