package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestRunContextValidate(t *testing.T) {
	base := RunContext{
		SocketPath:  "/tmp/herdr.sock",
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/home/u/proj",
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid context rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*RunContext)
		want   string
	}{
		{"socket", func(c *RunContext) { c.SocketPath = "" }, "HERDR_SOCKET_PATH"},
		{"workspace", func(c *RunContext) { c.WorkspaceID = "" }, "HERDR_WORKSPACE_ID"},
		{"tab", func(c *RunContext) { c.TabID = "" }, "HERDR_TAB_ID"},
		{"pane", func(c *RunContext) { c.PaneID = "" }, "HERDR_PANE_ID"},
		{"cwd", func(c *RunContext) { c.CWD = "" }, "working directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.mutate(&c)
			err := c.Validate()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestKindConstantsArePlainStrings(t *testing.T) {
	if KindCodex != "codex" || KindClaude != "claude" {
		t.Fatalf("kind constants = %q/%q", KindCodex, KindClaude)
	}
}

func TestPaneOwnershipAddRemoveAndOwns(t *testing.T) {
	o := PaneOwnership{SourcePaneID: "p0"}
	// Source pane is never owned.
	if o.Owns("p0") {
		t.Fatal("source pane must never be owned")
	}
	if o.Owns("") {
		t.Fatal("empty id must not be owned")
	}

	if err := o.Add("p1"); err != nil {
		t.Fatal(err)
	}
	if err := o.Add("p2"); err != nil {
		t.Fatal(err)
	}
	if !o.Owns("p1") || !o.Owns("p2") {
		t.Fatal("created panes must be owned")
	}
	// Duplicate add is rejected.
	if err := o.Add("p1"); err == nil {
		t.Fatal("duplicate pane add must error")
	}

	o.Remove("p1")
	if o.Owns("p1") {
		t.Fatal("removed pane must not be owned")
	}
	if !o.Owns("p2") {
		t.Fatal("p2 must still be owned")
	}
	// Remove of unknown id is a no-op.
	o.Remove("nope")
}

func TestPaneOwnershipCreatedPaneIDsInCreationOrder(t *testing.T) {
	o := PaneOwnership{SourcePaneID: "p0"}
	o.Add("left")
	o.Add("right")
	o.Add("candidate")
	got := o.CreatedPaneIDs()
	want := []string{"left", "right", "candidate"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CreatedPaneIDs = %v, want %v", got, want)
	}
	// Removing an intermediate pane keeps the remaining order.
	o.Remove("right")
	got = o.CreatedPaneIDs()
	want = []string{"left", "candidate"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after remove, CreatedPaneIDs = %v, want %v", got, want)
	}
}

func TestPaneOwnershipCloneIsIndependent(t *testing.T) {
	o := PaneOwnership{SourcePaneID: "p0"}
	o.Add("p1")
	c := o.Clone()
	c.Add("p2")
	if o.Owns("p2") {
		t.Fatal("clone mutation must not affect original")
	}
}

func TestBroadcastResultHasFailure(t *testing.T) {
	ok := BroadcastResult{Results: []TargetResult{{OK: true}, {OK: true}}}
	if ok.HasFailure() {
		t.Fatal("all-ok result must not report failure")
	}
	partial := BroadcastResult{Results: []TargetResult{{OK: true}, {OK: false}}}
	if !partial.HasFailure() {
		t.Fatal("partial failure must report failure")
	}
}
