package herdr_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdr/fake"
)

func newServer(t *testing.T, h fake.Handler) *fake.Server {
	t.Helper()
	s, err := fake.New(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func newClient(t *testing.T, path string, max int) *herdr.SocketClient {
	t.Helper()
	c, err := herdr.New(path, max)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestSnapshotDecode(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		if req.Method == "session.snapshot" {
			return fake.Response{Result: map[string]any{
				"type": "session_snapshot",
				"snapshot": map[string]any{
					"version":  "0.8.0",
					"protocol": 19,
				},
			}}
		}
		return fake.Response{Error: &herdr.Error{Code: "unknown_method"}}
	})
	c := newClient(t, s.Path(), 1<<20)

	snap, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Version != "0.8.0" || snap.Protocol != 19 {
		t.Fatalf("got %+v", snap)
	}
}

// TestSnapshotThenSplitOnSameClient is a regression test: the Herdr server is
// connection-per-request, so a snapshot followed by a split on the same client
// must each use a fresh connection and both succeed.
func TestSnapshotThenSplitOnSameClient(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		switch req.Method {
		case "session.snapshot":
			return fake.Response{Result: map[string]any{"type": "session_snapshot", "snapshot": map[string]any{"version": "0.8.0", "protocol": 19}}}
		case "pane.split":
			return fake.Response{Result: map[string]any{"type": "pane_info", "pane": map[string]any{"pane_id": "w1:pA"}}}
		}
		return fake.Response{Error: &herdr.Error{Code: "unknown_method"}}
	})
	c := newClient(t, s.Path(), 1<<20)

	if _, err := c.Snapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, err := c.SplitPane(context.Background(), herdr.SplitRequest{Direction: herdr.SplitDown})
	if err != nil {
		t.Fatalf("split after snapshot failed: %v", err)
	}
	if p.PaneID != "w1:pA" {
		t.Fatalf("pane = %q, want w1:pA", p.PaneID)
	}
}

func TestConcurrentRequests(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		switch req.Method {
		case "pane.split":
			return fake.Response{Result: map[string]any{"type": "pane_info", "pane": map[string]any{"pane_id": "w1:pA"}}, Delay: 30 * time.Millisecond}
		case "pane.close":
			return fake.Response{Result: map[string]any{"type": "ok"}}
		}
		return fake.Response{Error: &herdr.Error{Code: "unknown_method"}}
	})
	c := newClient(t, s.Path(), 1<<20)

	var wg sync.WaitGroup
	wg.Add(2)
	var splitPane string
	var splitErr, closeErr error

	go func() {
		defer wg.Done()
		p, err := c.SplitPane(context.Background(), herdr.SplitRequest{Direction: herdr.SplitDown})
		splitErr = err
		if err == nil {
			splitPane = p.PaneID
		}
	}()
	go func() {
		defer wg.Done()
		closeErr = c.ClosePane(context.Background(), "w1:pA")
	}()
	wg.Wait()

	if splitErr != nil {
		t.Fatalf("split: %v", splitErr)
	}
	if splitPane != "w1:pA" {
		t.Fatalf("split pane = %q", splitPane)
	}
	if closeErr != nil {
		t.Fatalf("close: %v", closeErr)
	}
}

func TestErrorEnvelopeToStructuredError(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		return fake.Response{Error: &herdr.Error{Code: "invalid_request", Message: "bad"}}
	})
	c := newClient(t, s.Path(), 1<<20)

	_, err := c.Snapshot(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if herdr.Code(err) != "invalid_request" {
		t.Fatalf("code = %q, want invalid_request", herdr.Code(err))
	}
}

func TestDisconnectReturnsError(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		return fake.Response{Close: true}
	})
	c := newClient(t, s.Path(), 1<<20)

	_, err := c.Snapshot(context.Background())
	if err == nil {
		t.Fatal("expected error on disconnect")
	}
}

func TestSubscriptionEventNotMistakenForResponse(t *testing.T) {
	eventLine := `{"event":"pane_created","data":{"type":"pane_created","pane":{"pane_id":"p1"}}}`
	s := newServer(t, func(req fake.Request) fake.Response {
		switch req.Method {
		case "events.subscribe":
			return fake.Response{
				Result: map[string]any{"type": "subscription_started"},
				Events: []string{eventLine},
			}
		case "session.snapshot":
			return fake.Response{Result: map[string]any{"type": "session_snapshot", "snapshot": map[string]any{"version": "0.8.0", "protocol": 19}}}
		}
		return fake.Response{Error: &herdr.Error{Code: "unknown_method"}}
	})
	c := newClient(t, s.Path(), 1<<20)

	h, err := c.Subscribe(context.Background(), []herdr.Subscription{{Type: "pane.created"}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	select {
	case ev := <-h.Events():
		if ev.Event != "pane_created" {
			t.Fatalf("event = %q, want pane_created", ev.Event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event received")
	}

	snap, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Version != "0.8.0" {
		t.Fatalf("snapshot version = %q", snap.Version)
	}
}

func TestOversizedMessageRejected(t *testing.T) {
	s := newServer(t, func(req fake.Request) fake.Response {
		return fake.Response{Result: map[string]any{"type": "ok"}}
	})
	c := newClient(t, s.Path(), 1024)

	big := make([]byte, 2048)
	for i := range big {
		big[i] = 'a'
	}
	_, err := c.PromptAgent(context.Background(), "agent", string(big))
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, herdr.ErrMessageTooLarge) {
		t.Fatalf("err = %v, want ErrMessageTooLarge", err)
	}
}
