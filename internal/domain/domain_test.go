package domain

import (
	"strings"
	"testing"
)

func TestAgentKindValid(t *testing.T) {
	if !KindCodex.Valid() || !KindClaude.Valid() {
		t.Fatal("codex and claude must be valid kinds")
	}
	if AgentKind("grok").Valid() {
		t.Fatal("unknown kind must not be valid")
	}
}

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

func TestPaneOwnershipCreatedPaneIDsOrder(t *testing.T) {
	o := PaneOwnership{SourcePaneID: "p0", CodexPaneID: "p1", ClaudePaneID: "p2"}
	got := o.CreatedPaneIDs()
	want := []string{"p2", "p1"} // Claude first, then Codex
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestPaneOwnershipNeverIncludesSource(t *testing.T) {
	o := PaneOwnership{SourcePaneID: "p0", CodexPaneID: "p1", ClaudePaneID: "p2"}
	if o.Owns("p0") {
		t.Fatal("source pane must never be owned")
	}
	if !o.Owns("p1") || !o.Owns("p2") {
		t.Fatal("created panes must be owned")
	}
	if o.Owns("") {
		t.Fatal("empty id must not be owned")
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
