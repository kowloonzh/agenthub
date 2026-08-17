// Package e2e contains end-to-end tests that exercise the full app
// orchestration against a fake Herdr socket server (and, separately, a real
// Herdr session).
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdr/fake"
	"github.com/kowloonzh/agenthub/internal/preflight"
	"github.com/kowloonzh/agenthub/internal/tui"
)

const fixture4 = `version = 1
initial_agents = ["codex", "claude"]
startup_timeout = "45s"
prompt_timeout = "30s"

[[agents]]
id = "codex"
label = "Codex"
kind = "codex"
args = []

[[agents]]
id = "claude"
label = "Claude"
kind = "claude"
args = []

[[agents]]
id = "codex-deepseek"
label = "codex-deepseek"
kind = "codex"
args = ["--profile", "deepseek"]

[[agents]]
id = "pi"
label = "pi"
kind = "pi"
args = []
`

func mustLoad(t *testing.T, content string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func mustFixtureConfig(t *testing.T) *config.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(fixture4), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// PromptCall mirrors a recorded prompt.
type PromptCall struct {
	Target string
	Text   string
}

// fakeHerdr drives the fake socket server, recording the wire-level request
// sequence and simulating an authoritative layout (creation order minus
// closed panes, which is canonical by construction).
type fakeHerdr struct {
	mu      sync.Mutex
	panes   int
	calls   []string
	starts  []herdr.StartAgentRequest
	prompts []PromptCall
	closes  []string
	splits  []string
	swaps   [][2]string
	ratios  []herdr.SetSplitRatioRequest

	// Failure injection.
	failSplitFrom  int // fail splits numbered >= this (1-based); 0 = never
	failStartPane  string
	neverReadyPane string
	failRatio      bool
	failSwapFrom   int // fail swaps numbered >= this (1-based); 0 = never
	failClosePane  string
	// failRatioAfterClose fails ratio requests issued after the first close.
	failRatioAfterClose bool
}

func (f *fakeHerdr) handler(req fake.Request) fake.Response {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req.Method)

	switch req.Method {
	case "session.snapshot":
		return fake.Response{Result: map[string]any{
			"type": "session_snapshot",
			"snapshot": map[string]any{
				"version":    "0.8.0",
				"protocol":   19,
				"workspaces": []any{map[string]any{"workspace_id": "w1"}},
				"tabs":       []any{map[string]any{"tab_id": "w1:t1", "workspace_id": "w1"}},
				"layouts": []any{map[string]any{
					"workspace_id": "w1", "tab_id": "w1:t1",
					"area":  map[string]any{"x": 0, "y": 0, "width": 100, "height": 61},
					"panes": []any{map[string]any{"pane_id": "w1:p1", "focused": true}},
				}},
			},
		}}

	case "pane.layout":
		var p struct {
			PaneID string `json:"pane_id"`
		}
		_ = json.Unmarshal(req.Params, &p)
		return fake.Response{Result: map[string]any{
			"type":   "pane_layout",
			"layout": f.layoutLocked(),
		}}

	case "pane.split":
		var p struct {
			Direction string `json:"direction"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.panes++
		if f.failSplitFrom > 0 && f.panes >= f.failSplitFrom {
			return fake.Response{Error: &herdr.Error{Code: "split_failed", Message: "injected split failure"}}
		}
		id := fmt.Sprintf("w1:p%d", f.panes+1)
		f.splits = append(f.splits, p.Direction)
		return fake.Response{Result: map[string]any{
			"type": "pane_info",
			"pane": map[string]any{"pane_id": id, "workspace_id": "w1", "tab_id": "w1:t1"},
		}}

	case "pane.swap":
		var p struct {
			Source string `json:"source_pane_id"`
			Target string `json:"target_pane_id"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.swaps = append(f.swaps, [2]string{p.Source, p.Target})
		if f.failSwapFrom > 0 && len(f.swaps) >= f.failSwapFrom {
			return fake.Response{Error: &herdr.Error{Code: "swap_failed", Message: "injected swap failure"}}
		}
		return fake.Response{Result: map[string]any{
			"type": "pane_swap",
			"swap": map[string]any{"changed": true},
		}}

	case "layout.set_split_ratio":
		var p struct {
			Path  []bool  `json:"path"`
			Ratio float64 `json:"ratio"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if f.failRatio || (f.failRatioAfterClose && len(f.closes) > 0) {
			return fake.Response{Error: &herdr.Error{Code: "ratio_failed", Message: "injected ratio failure"}}
		}
		f.ratios = append(f.ratios, herdr.SetSplitRatioRequest{Path: p.Path, Ratio: p.Ratio})
		return fake.Response{Result: map[string]any{"type": "layout_split_ratio_set"}}

	case "pane.close":
		var p struct {
			PaneID string `json:"pane_id"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.closes = append(f.closes, p.PaneID)
		if f.failClosePane != "" && p.PaneID == f.failClosePane {
			return fake.Response{Error: &herdr.Error{Code: "close_failed", Message: "injected close failure"}}
		}
		return fake.Response{Result: map[string]any{"type": "ok"}}

	case "agent.start":
		var sr herdr.StartAgentRequest
		_ = json.Unmarshal(req.Params, &sr)
		f.starts = append(f.starts, sr)
		if f.failStartPane != "" && sr.PaneID == f.failStartPane {
			return fake.Response{Error: &herdr.Error{Code: "agent_start_failed", Message: "injected start failure"}}
		}
		return fake.Response{Result: map[string]any{
			"type":  "agent_started",
			"agent": map[string]any{"name": sr.Name, "pane_id": sr.PaneID, "agent_status": "working", "launch_pending": true},
		}}

	case "agent.get":
		var p struct {
			Target string `json:"target"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if f.neverReadyPane != "" && p.Target == f.neverReadyPane {
			return fake.Response{Result: map[string]any{
				"type":  "agent_info",
				"agent": map[string]any{"name": p.Target, "pane_id": p.Target, "agent_status": "working", "launch_pending": true},
			}}
		}
		return fake.Response{Result: map[string]any{
			"type":  "agent_info",
			"agent": map[string]any{"name": p.Target, "pane_id": p.Target, "agent_status": "idle", "interactive_ready": true},
		}}

	case "agent.prompt":
		var p struct {
			Target string `json:"target"`
			Text   string `json:"text"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.prompts = append(f.prompts, PromptCall{Target: p.Target, Text: p.Text})
		return fake.Response{Result: map[string]any{
			"type":  "agent_prompted",
			"agent": map[string]any{"agent_status": "working"},
		}}

	case "events.subscribe":
		return fake.Response{Result: map[string]any{"type": "subscription_started"}}
	}

	return fake.Response{Error: &herdr.Error{Code: "unknown_method", Message: req.Method}}
}

// layoutLocked returns the authoritative layout: the source pane plus every
// created pane that has not been closed, positioned in creation order.
func (f *fakeHerdr) layoutLocked() map[string]any {
	closed := map[string]bool{}
	for _, id := range f.closes {
		closed[id] = true
	}
	panes := []any{map[string]any{"pane_id": "w1:p1", "rect": map[string]any{"x": 0, "y": 100, "width": 100, "height": 7}}}
	for i := 1; i <= f.panes; i++ {
		id := fmt.Sprintf("w1:p%d", i+1)
		if closed[id] {
			continue
		}
		panes = append(panes, map[string]any{"pane_id": id, "rect": map[string]any{"x": i, "y": i, "width": 10, "height": 10}})
	}
	return map[string]any{"workspace_id": "w1", "tab_id": "w1:t1", "panes": panes}
}

func (f *fakeHerdr) callsSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// livePaneCount is the number of created-but-not-closed agent panes.
func (f *fakeHerdr) livePaneCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	closed := map[string]bool{}
	for _, id := range f.closes {
		closed[id] = true
	}
	n := 0
	for i := 1; i <= f.panes; i++ {
		id := fmt.Sprintf("w1:p%d", i+1)
		if !closed[id] {
			n++
		}
	}
	return n
}

func (f *fakeHerdr) snapshot() (starts []herdr.StartAgentRequest, prompts []PromptCall, closes, splits []string, swaps [][2]string, ratios []herdr.SetSplitRatioRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]herdr.StartAgentRequest(nil), f.starts...),
		append([]PromptCall(nil), f.prompts...),
		append([]string(nil), f.closes...),
		append([]string(nil), f.splits...),
		append([][2]string(nil), f.swaps...),
		append([]herdr.SetSplitRatioRequest(nil), f.ratios...)
}

func startFake(t *testing.T, fh *fakeHerdr) (herdr.Client, func()) {
	t.Helper()
	s, err := fake.New(fh.handler)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	client, err := herdr.New(s.Path(), config.MessageSizeLimit)
	if err != nil {
		t.Fatal(err)
	}
	return client, func() {
		client.Close()
		s.Close()
	}
}

func newApp(t *testing.T, fh *fakeHerdr) *app.App {
	t.Helper()
	client, stop := startFake(t, fh)
	t.Cleanup(stop)
	a := app.New(client, preflight.Env{
		HerdrEnv:    "1",
		SocketPath:  "/tmp/fake.sock",
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/tmp/proj",
	}, mustFixtureConfig(t))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	if err := a.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	return a
}

func waitResult(t *testing.T, results <-chan domain.BroadcastResult) domain.BroadcastResult {
	t.Helper()
	select {
	case r := <-results:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for broadcast result")
		return domain.BroadcastResult{}
	}
}

func promptTargets(prompts []PromptCall) map[string]int {
	out := map[string]int{}
	for _, p := range prompts {
		out[p.Target]++
	}
	return out
}

// driver wires the app, the TUI, and the mouse-cards like the run bridge does.
type driver struct {
	a *app.App
	m tui.Model
}

func newDriver(t *testing.T, fh *fakeHerdr) *driver {
	t.Helper()
	a := newApp(t, fh)
	m := tui.New(domain.StateReady, a.Catalog(), a.ActiveAgents())
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 8})
	return &driver{a: a, m: nm.(tui.Model)}
}

func (d *driver) controlBar() string {
	return strings.Split(ansiStrip(d.m.View().Content), "\n")[0]
}

func (d *driver) clickCard(t *testing.T, agentID string) error {
	t.Helper()
	var x int
	found := false
	for _, h := range d.m.CardHitboxes() {
		if h.AgentID == agentID {
			x = h.X
			found = true
		}
	}
	if !found {
		t.Fatalf("card %q not found", agentID)
	}
	nm, cmd := d.m.Update(tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
	d.m = nm.(tui.Model)
	if cmd == nil {
		return fmt.Errorf("no command for card %q", agentID)
	}
	switch msg := cmd().(type) {
	case tui.EnableAgentMsg:
		nm, _ := d.m.Update(tui.StateMsg{State: domain.StateUpdatingAgents})
		d.m = nm.(tui.Model)
		err := d.a.EnableAgent(context.Background(), msg.AgentID)
		var active []domain.ActiveAgent
		if err == nil {
			active = d.a.ActiveAgents()
		}
		nm, _ = d.m.Update(tui.MutationResultMsg{AgentID: msg.AgentID, Enable: true, OK: err == nil, Err: err, Active: active})
		d.m = nm.(tui.Model)
		return err
	case tui.DisableAgentMsg:
		nm, _ := d.m.Update(tui.StateMsg{State: domain.StateUpdatingAgents})
		d.m = nm.(tui.Model)
		err := d.a.DisableAgent(context.Background(), msg.AgentID)
		var active []domain.ActiveAgent
		if err == nil {
			active = d.a.ActiveAgents()
		}
		nm, _ = d.m.Update(tui.MutationResultMsg{AgentID: msg.AgentID, Enable: false, OK: err == nil, Err: err, Active: active})
		d.m = nm.(tui.Model)
		return err
	default:
		return fmt.Errorf("unexpected command message %T", cmd())
	}
}

func (d *driver) submit(t *testing.T, text string) domain.BroadcastResult {
	t.Helper()
	if _, err := d.a.Submit(text); err != nil {
		t.Fatal(err)
	}
	return waitResult(t, d.a.Results())
}

func ansiStrip(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		if r == '\x1b' {
			inEsc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TestFakeE2EMainSequence proves the canonical dynamic sequence 2→3→4→3→2→1
// with mouse-card clicks, exact wire args, target snapshots, ownership, and a
// preserved control bar and composer throughout.
func TestFakeE2EMainSequence(t *testing.T) {
	fh := &fakeHerdr{}
	d := newDriver(t, fh)
	defer d.a.Shutdown()

	// 1. Only the initial two agents started.
	starts, _, _, splits, _, _ := fh.snapshot()
	if len(starts) != 2 {
		t.Fatalf("initial starts = %d, want 2", len(starts))
	}
	if !reflect.DeepEqual(splits, []string{"down", "right"}) {
		t.Fatalf("initial splits = %v, want [down right]", splits)
	}
	byKind := map[string]herdr.StartAgentRequest{}
	for _, s := range starts {
		byKind[s.Kind] = s
	}
	if byKind["codex"].Args != nil || byKind["claude"].Args != nil {
		t.Fatalf("initial args must be empty")
	}

	// 2. Broadcast #1 -> codex + claude.
	r := d.submit(t, "msg-1")
	if len(r.Results) != 2 {
		t.Fatalf("broadcast #1 targets = %d, want 2", len(r.Results))
	}
	assertBarAndComposer(t, d)

	// 3. Enable codex-deepseek via a mouse click (2->3).
	if err := d.clickCard(t, "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	starts, _, _, _, _, _ = fh.snapshot()
	if len(starts) != 3 {
		t.Fatalf("starts = %d, want 3", len(starts))
	}
	ds := starts[2]
	if ds.Kind != "codex" || !reflect.DeepEqual(ds.Args, []string{"--profile", "deepseek"}) {
		t.Fatalf("codex-deepseek start = %+v", ds)
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek"}) {
		t.Fatalf("active = %v", got)
	}
	if got := fh.livePaneCount(); got != 3 {
		t.Fatalf("live panes = %d, want 3", got)
	}
	assertBarAndComposer(t, d)

	// 4. Broadcast #2 -> three agents.
	r = d.submit(t, "msg-2")
	if len(r.Results) != 3 {
		t.Fatalf("broadcast #2 targets = %d, want 3", len(r.Results))
	}
	ids := map[string]bool{}
	for _, tr := range r.Results {
		ids[tr.AgentID] = true
	}
	for _, id := range []string{"codex", "claude", "codex-deepseek"} {
		if !ids[id] {
			t.Fatalf("broadcast #2 missing %s: %+v", id, r.Results)
		}
	}

	// 5. Enable pi (3->4).
	if err := d.clickCard(t, "pi"); err != nil {
		t.Fatal(err)
	}
	starts, _, _, _, _, _ = fh.snapshot()
	pi := starts[3]
	if pi.Kind != "pi" || pi.Args != nil {
		t.Fatalf("pi start = %+v", pi)
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}

	// 6. Broadcast #3 -> four agents.
	r = d.submit(t, "msg-3")
	if len(r.Results) != 4 {
		t.Fatalf("broadcast #3 targets = %d, want 4", len(r.Results))
	}

	// 7. Disable claude via a mouse click (4->3).
	if err := d.clickCard(t, "claude"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "codex-deepseek", "pi"}) {
		t.Fatalf("active = %v", got)
	}

	// 8. Broadcast #4 -> codex, codex-deepseek, pi only.
	r = d.submit(t, "msg-4")
	if len(r.Results) != 3 {
		t.Fatalf("broadcast #4 targets = %d, want 3", len(r.Results))
	}
	for _, tr := range r.Results {
		if tr.AgentID == "claude" {
			t.Fatalf("broadcast #4 leaked to closed claude: %+v", r.Results)
		}
	}
	assertBarAndComposer(t, d)

	// 9. Disable codex-deepseek (3->2) and pi (2->1).
	if err := d.clickCard(t, "codex-deepseek"); err != nil {
		t.Fatal(err)
	}
	if err := d.clickCard(t, "pi"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex"}) {
		t.Fatalf("active = %v", got)
	}

	// 10. The last active agent cannot be disabled.
	if err := d.clickCard(t, "codex"); err == nil {
		t.Fatal("closing the last agent must fail")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex"}) {
		t.Fatalf("active = %v", got)
	}

	// 11. Broadcast #5 -> codex only.
	r = d.submit(t, "msg-5")
	if len(r.Results) != 1 || r.Results[0].AgentID != "codex" {
		t.Fatalf("broadcast #5 = %+v", r.Results)
	}

	// 12. The control bar and composer survive every step.
	assertBarAndComposer(t, d)
	bar := d.controlBar()
	for _, card := range []string{"Codex", "Claude", "codex-deepseek", "pi"} {
		if !strings.Contains(bar, card) {
			t.Fatalf("control bar missing %q: %q", card, bar)
		}
	}
	if !strings.Contains(bar, "[✓ Codex") {
		t.Fatalf("codex must be active: %q", bar)
	}

	// 13. /exit leaves only the source pane and the tab.
	if err := d.a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	_, _, closes, _, _, _ := fh.snapshot()
	for _, id := range closes {
		if id == "w1:p1" {
			t.Fatal("source pane must never be closed")
		}
	}
	// Every created agent pane was closed.
	openPanes := fh.layoutLocked()["panes"].([]any)
	if len(openPanes) != 1 {
		t.Fatalf("panes after shutdown = %d, want 1 (source)", len(openPanes))
	}
}

func assertBarAndComposer(t *testing.T, d *driver) {
	t.Helper()
	v := d.m.View()
	if !v.AltScreen {
		t.Fatal("TUI must use the Alt Screen for stable local mouse coordinates")
	}
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode = %v, want cell motion", v.MouseMode)
	}
	content := ansiStrip(v.Content)
	lines := strings.Split(content, "\n")
	if !strings.HasPrefix(lines[0], "AgentHub") {
		t.Fatalf("control bar not on the first line: %q", lines[0])
	}
	if !strings.Contains(content, "›") {
		t.Fatalf("composer prompt missing after mutation: %q", content)
	}
}

func activeIDs(a *app.App) []string {
	active := a.ActiveAgents()
	out := make([]string, 0, len(active))
	for _, aa := range active {
		out = append(out, aa.Definition.ID)
	}
	return out
}

// ---- independent failure cases ----

func TestFakeE2EEnableSplitFailure(t *testing.T) {
	fh := &fakeHerdr{failSplitFrom: 3} // setup uses splits 1-2
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	if err := d.clickCard(t, "pi"); err == nil {
		t.Fatal("expected split failure")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	// Next broadcast still reaches codex + claude.
	r := d.submit(t, "after")
	if len(r.Results) != 2 {
		t.Fatalf("targets = %d, want 2", len(r.Results))
	}
}

func TestFakeE2EEnableStartFailure(t *testing.T) {
	fh := &fakeHerdr{failStartPane: "w1:p4"} // the pi candidate
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	if err := d.clickCard(t, "pi"); err == nil {
		t.Fatal("expected start failure")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	// Candidate pane was rolled back.
	_, _, closes, _, _, _ := fh.snapshot()
	if len(closes) != 1 || closes[0] != "w1:p4" {
		t.Fatalf("closes = %v, want [w1:p4]", closes)
	}
	r := d.submit(t, "after")
	if len(r.Results) != 2 {
		t.Fatalf("targets = %d, want 2", len(r.Results))
	}
}

func TestFakeE2EEnableReadyTimeout(t *testing.T) {
	cfg := mustLoad(t, `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
[[agents]]
id = "codex-deepseek"
kind = "codex"
[[agents]]
id = "pi"
kind = "pi"
timeout = "1s"
`)
	fh := &fakeHerdr{neverReadyPane: "w1:p4"} // the pi candidate
	client, stop := startFake(t, fh)
	defer stop()
	a := app.New(client, preflight.Env{
		HerdrEnv: "1", SocketPath: "/tmp/fake.sock", WorkspaceID: "w1", TabID: "w1:t1", PaneID: "w1:p1", CWD: "/tmp/proj",
	}, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := a.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	if err := a.EnableAgent(context.Background(), "pi"); err == nil {
		t.Fatal("expected ready timeout")
	}
	if got := activeIDs(a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
}

func TestFakeE2EEnableRatioFailureRollsBack(t *testing.T) {
	fh := &fakeHerdr{failRatio: true}
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	// 2->3 does a ratio change; it must fail and roll back the candidate.
	if err := d.clickCard(t, "pi"); err == nil {
		t.Fatal("expected ratio failure")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Fatalf("active = %v", got)
	}
	if got := fh.livePaneCount(); got != 2 {
		t.Fatalf("live panes = %d, want 2", got)
	}
}

func TestFakeE2EDisableSwapFailureKeepsSet(t *testing.T) {
	fh := &fakeHerdr{failSwapFrom: 2} // setup uses swap 1; the disable's swap-to-leaf is swap 2
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	if err := d.clickCard(t, "pi"); err != nil {
		t.Fatal(err)
	}
	if err := d.clickCard(t, "codex"); err == nil {
		t.Fatal("expected swap failure when removing codex")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("active = %v", got)
	}
}

func TestFakeE2EDisableCloseFailureKeepsSet(t *testing.T) {
	fh := &fakeHerdr{}
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	if err := d.clickCard(t, "pi"); err != nil {
		t.Fatal(err)
	}
	piPane := ""
	for _, aa := range d.a.ActiveAgents() {
		if aa.Definition.ID == "pi" {
			piPane = aa.PaneID
		}
	}
	fh.mu.Lock()
	fh.failClosePane = piPane
	fh.mu.Unlock()
	if err := d.clickCard(t, "pi"); err == nil {
		t.Fatal("expected close failure")
	}
	if got := activeIDs(d.a); !reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("active = %v", got)
	}
}

func TestFakeE2EDisableDegradedAfterClose(t *testing.T) {
	fh := &fakeHerdr{}
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	if err := d.clickCard(t, "pi"); err != nil {
		t.Fatal(err)
	}
	// The close succeeds, but the post-close normalization (ratio) fails.
	fh.mu.Lock()
	fh.failRatioAfterClose = true
	fh.mu.Unlock()
	err := d.clickCard(t, "pi")
	if err == nil || !strings.Contains(err.Error(), "degraded") {
		t.Fatalf("expected degraded error, got %v", err)
	}
	if got := activeIDs(d.a); reflect.DeepEqual(got, []string{"codex", "claude", "pi"}) {
		t.Fatalf("pi must be removed after a successful close: %v", got)
	}
	// The closed runtime is never re-added to the targets.
	r := d.submit(t, "after")
	for _, tr := range r.Results {
		if tr.AgentID == "pi" {
			t.Fatalf("closed runtime still targeted: %+v", r.Results)
		}
	}
}

func TestFakeE2ENoLayoutApplyEver(t *testing.T) {
	fh := &fakeHerdr{}
	d := newDriver(t, fh)
	defer d.a.Shutdown()
	_ = d.clickCard(t, "codex-deepseek")
	_ = d.clickCard(t, "pi")
	_ = d.clickCard(t, "claude")
	// The fake server returns unknown_method for layout.apply; any call would
	// have failed the operation. Also assert no "apply" method was recorded.
	methods := fh.callsSnapshot()
	for _, m := range methods {
		if strings.Contains(m, "apply") {
			t.Fatalf("layout.apply must never be used, saw %q", m)
		}
	}
}
