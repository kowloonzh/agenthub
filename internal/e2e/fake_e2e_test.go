// Package e2e contains end-to-end tests that exercise the full app
// orchestration against a fake Herdr socket server (and, separately, a real
// Herdr session).
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdr/fake"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

// fakeHerdr drives the fake socket server and records the request sequence.
type fakeHerdr struct {
	mu       sync.Mutex
	panes    int
	methods  []string
	prompts  []string
	closes   []string
	splits   []string
}

func (f *fakeHerdr) handler(req fake.Request) fake.Response {
	f.mu.Lock()
	f.methods = append(f.methods, req.Method)
	f.mu.Unlock()

	switch req.Method {
	case "session.snapshot":
		return fake.Response{Result: map[string]any{
			"type": "session_snapshot",
			"snapshot": map[string]any{
				"version":  "0.8.0",
				"protocol": 19,
				"workspaces": []any{map[string]any{"workspace_id": "w1"}},
				"tabs":       []any{map[string]any{"tab_id": "w1:t1", "workspace_id": "w1"}},
				"layouts": []any{map[string]any{
					"workspace_id": "w1", "tab_id": "w1:t1",
					"area": map[string]any{"x": 0, "y": 0, "width": 100, "height": 61},
					"panes": []any{map[string]any{"pane_id": "w1:p1", "focused": true}},
				}},
			},
		}}

	case "pane.split":
		var p struct {
			Direction string `json:"direction"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.mu.Lock()
		f.panes++
		id := fmt.Sprintf("w1:p%d", f.panes+1)
		f.splits = append(f.splits, p.Direction)
		f.mu.Unlock()
		return fake.Response{Result: map[string]any{
			"type": "pane_info",
			"pane": map[string]any{"pane_id": id, "workspace_id": "w1", "tab_id": "w1:t1"},
		}}

	case "pane.swap":
		return fake.Response{Result: map[string]any{
			"type": "pane_swap",
			"swap": map[string]any{"changed": true, "source_pane_id": "w1:p1", "focused_pane_id": "w1:p1"},
		}}

	case "pane.close":
		var p struct {
			PaneID string `json:"pane_id"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.mu.Lock()
		f.closes = append(f.closes, p.PaneID)
		f.mu.Unlock()
		return fake.Response{Result: map[string]any{"type": "ok"}}

	case "agent.start":
		var p struct {
			Name   string `json:"name"`
			PaneID string `json:"pane_id"`
		}
		_ = json.Unmarshal(req.Params, &p)
		return fake.Response{Result: map[string]any{
			"type": "agent_started",
			"agent": map[string]any{"name": p.Name, "pane_id": p.PaneID, "agent_status": "working", "launch_pending": true},
		}}

	case "agent.get":
		var p struct {
			Target string `json:"target"`
		}
		_ = json.Unmarshal(req.Params, &p)
		return fake.Response{Result: map[string]any{
			"type": "agent_info",
			"agent": map[string]any{"name": p.Target, "pane_id": "w1:p9", "agent_status": "idle", "interactive_ready": true},
		}}

	case "agent.prompt":
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(req.Params, &p)
		f.mu.Lock()
		f.prompts = append(f.prompts, p.Text)
		f.mu.Unlock()
		return fake.Response{Result: map[string]any{
			"type": "agent_prompted",
			"agent": map[string]any{"agent_status": "working"},
		}}

	case "events.subscribe":
		return fake.Response{Result: map[string]any{"type": "subscription_started"}}
	}

	return fake.Response{Error: &herdr.Error{Code: "unknown_method", Message: req.Method}}
}

func TestFakeHerdrEndToEnd(t *testing.T) {
	fh := &fakeHerdr{}
	s, err := fake.New(fh.handler)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	client, err := herdr.New(s.Path(), config.MessageSizeLimit)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	a := app.New(client, preflight.Env{
		HerdrEnv:    "1",
		SocketPath:  s.Path(),
		WorkspaceID: "w1",
		TabID:       "w1:t1",
		PaneID:      "w1:p1",
		CWD:         "/tmp/proj",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := a.Setup(ctx); err != nil {
		t.Fatal(err)
	}

	// Verify the layout was created (down → swap → right).
	fh.mu.Lock()
	splits := append([]string(nil), fh.splits...)
	fh.mu.Unlock()
	wantSplits := []string{"down", "right"}
	if len(splits) != 2 || splits[0] != wantSplits[0] || splits[1] != wantSplits[1] {
		t.Fatalf("splits = %v, want %v", splits, wantSplits)
	}

	// Broadcast a message and verify both agents receive it.
	if _, err := a.Submit("sentin-el-42"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-a.Results():
		if len(r.Results) != 2 {
			t.Fatalf("results = %d, want 2", len(r.Results))
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for broadcast")
	}

	// Shutdown and verify close order (Claude then Codex).
	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}

	fh.mu.Lock()
	prompts := append([]string(nil), fh.prompts...)
	closes := append([]string(nil), fh.closes...)
	methods := append([]string(nil), fh.methods...)
	fh.mu.Unlock()

	if len(prompts) != 2 || prompts[0] != "sentin-el-42" || prompts[1] != "sentin-el-42" {
		t.Fatalf("prompts = %v, want two copies of the sentinel", prompts)
	}
	// Close order: Claude pane (w1:p3) then Codex pane (w1:p2).
	wantCloses := []string{"w1:p3", "w1:p2"}
	if len(closes) != 2 || closes[0] != wantCloses[0] || closes[1] != wantCloses[1] {
		t.Fatalf("closes = %v, want %v", closes, wantCloses)
	}
	// Never close the source pane.
	for _, c := range closes {
		if c == "w1:p1" {
			t.Fatalf("source pane was closed: %v", closes)
		}
	}

	// Sanity: expected method sequence present.
	found := map[string]bool{}
	for _, m := range methods {
		found[m] = true
	}
	for _, want := range []string{"session.snapshot", "pane.split", "pane.swap", "agent.start", "agent.prompt", "pane.close", "events.subscribe"} {
		if !found[want] {
			t.Fatalf("missing method %q in %v", want, methods)
		}
	}
}
