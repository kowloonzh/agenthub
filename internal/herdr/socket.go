package herdr

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// defaultRequestTimeout bounds a request/response round-trip when the caller
// supplies no deadline (agent.start can take up to 30s).
const defaultRequestTimeout = 60 * time.Second

// SocketClient is a Herdr Unix-socket client. The Herdr server is
// connection-per-request for request/response methods (it closes the
// connection after each response), so every call dials a fresh connection.
// Only the subscription endpoint keeps a long-lived connection.
type SocketClient struct {
	socketPath string
	maxMessage int

	mu     sync.Mutex
	nextID uint64
}

// New returns a client for the given socket path.
func New(socketPath string, maxMessage int) (*SocketClient, error) {
	if maxMessage <= 0 {
		maxMessage = 1 << 20
	}
	return &SocketClient{socketPath: socketPath, maxMessage: maxMessage}, nil
}

// Close is a no-op: there is no persistent request connection to close.
func (c *SocketClient) Close() error { return nil }

// call performs one request on a fresh connection and returns the raw result.
func (c *SocketClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.nextID++
	id := fmt.Sprintf("ah-%d", c.nextID)
	c.mu.Unlock()

	conn, err := dialConn(c.socketPath, c.maxMessage)
	if err != nil {
		return nil, err
	}
	defer conn.close()

	deadline := time.Now().Add(defaultRequestTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.nc.SetDeadline(deadline); err != nil {
		return nil, err
	}

	req := requestEnvelope{ID: id, Method: method, Params: rawParams}
	if err := conn.write(req); err != nil {
		return nil, err
	}

	line, err := conn.read()
	if err != nil {
		return nil, err
	}

	var resp responseEnvelope
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("herdr: malformed response: %w", err)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	return resp.Result, nil
}

func (c *SocketClient) Snapshot(ctx context.Context) (*Snapshot, error) {
	raw, err := c.call(ctx, "session.snapshot", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Snapshot Snapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode snapshot: %w", err)
	}
	return &out.Snapshot, nil
}

func (c *SocketClient) PaneLayout(ctx context.Context, paneID string) (*Layout, error) {
	raw, err := c.call(ctx, "pane.layout", map[string]any{"pane_id": paneID})
	if err != nil {
		return nil, err
	}
	var out struct {
		Layout Layout `json:"layout"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode layout: %w", err)
	}
	return &out.Layout, nil
}

func (c *SocketClient) SplitPane(ctx context.Context, req SplitRequest) (*PaneInfo, error) {
	raw, err := c.call(ctx, "pane.split", req)
	if err != nil {
		return nil, err
	}
	var out struct {
		Pane PaneInfo `json:"pane"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode split: %w", err)
	}
	return &out.Pane, nil
}

func (c *SocketClient) SwapPanes(ctx context.Context, sourcePaneID, targetPaneID string) (*SwapResult, error) {
	raw, err := c.call(ctx, "pane.swap", map[string]any{
		"source_pane_id": sourcePaneID,
		"target_pane_id": targetPaneID,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Swap SwapResult `json:"swap"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode swap: %w", err)
	}
	return &out.Swap, nil
}

func (c *SocketClient) ClosePane(ctx context.Context, paneID string) error {
	_, err := c.call(ctx, "pane.close", map[string]any{"pane_id": paneID})
	return err
}

func (c *SocketClient) SetSplitRatio(ctx context.Context, req SetSplitRatioRequest) error {
	_, err := c.call(ctx, "layout.set_split_ratio", map[string]any{
		"path":  req.Path,
		"ratio": req.Ratio,
	})
	return err
}

func (c *SocketClient) FocusPane(ctx context.Context, paneID string) error {
	_, err := c.call(ctx, "pane.focus", map[string]any{"pane_id": paneID})
	return err
}

func (c *SocketClient) StartAgent(ctx context.Context, req StartAgentRequest) (*AgentInfo, error) {
	raw, err := c.call(ctx, "agent.start", req)
	if err != nil {
		return nil, err
	}
	var out struct {
		Agent AgentInfo `json:"agent"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode agent start: %w", err)
	}
	return &out.Agent, nil
}

func (c *SocketClient) GetAgent(ctx context.Context, target string) (*AgentInfo, error) {
	raw, err := c.call(ctx, "agent.get", map[string]any{"target": target})
	if err != nil {
		return nil, err
	}
	var out struct {
		Agent AgentInfo `json:"agent"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode agent get: %w", err)
	}
	return &out.Agent, nil
}

func (c *SocketClient) PromptAgent(ctx context.Context, target, text string) (*AgentInfo, error) {
	raw, err := c.call(ctx, "agent.prompt", map[string]any{"target": target, "text": text})
	if err != nil {
		return nil, err
	}
	var out struct {
		Agent AgentInfo `json:"agent"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("herdr: decode agent prompt: %w", err)
	}
	return &out.Agent, nil
}

// Subscribe opens a dedicated, long-lived subscription connection.
func (c *SocketClient) Subscribe(ctx context.Context, subs []Subscription) (SubscriptionHandle, error) {
	sc, err := dialConn(c.socketPath, c.maxMessage)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := sc.nc.SetDeadline(deadline); err != nil {
		sc.close()
		return nil, err
	}

	req := requestEnvelope{ID: "sub-0", Method: "events.subscribe", Params: mustJSON(map[string]any{"subscriptions": subs})}
	line, err := json.Marshal(req)
	if err != nil {
		sc.close()
		return nil, err
	}
	if err := sc.writeRaw(line); err != nil {
		sc.close()
		return nil, err
	}

	respLine, err := sc.read()
	if err != nil {
		sc.close()
		return nil, err
	}
	var resp responseEnvelope
	if err := json.Unmarshal(respLine, &resp); err != nil {
		sc.close()
		return nil, fmt.Errorf("herdr: malformed subscribe response: %w", err)
	}
	if resp.Error != nil {
		sc.close()
		return nil, resp.Error
	}

	if err := sc.nc.SetDeadline(time.Time{}); err != nil {
		sc.close()
		return nil, err
	}

	h := &subscriptionHandle{
		events: make(chan Event, 16),
		conn:   sc,
		done:   make(chan struct{}),
	}
	go h.readLoop()
	return h, nil
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

type subscriptionHandle struct {
	events    chan Event
	conn      *conn
	done      chan struct{}
	closeOnce sync.Once
}

func (h *subscriptionHandle) Events() <-chan Event { return h.events }

func (h *subscriptionHandle) Close() error {
	var err error
	h.closeOnce.Do(func() {
		close(h.done)
		err = h.conn.close()
	})
	return err
}

func (h *subscriptionHandle) readLoop() {
	defer close(h.events)
	for {
		line, err := h.conn.read()
		if err != nil {
			return
		}
		var ev eventEnvelope
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		if ev.Event == "" {
			continue
		}
		select {
		case h.events <- Event{Event: ev.Event, Data: ev.Data}:
		case <-h.done:
			return
		}
	}
}
