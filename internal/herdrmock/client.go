// Package herdrmock provides an in-memory herdr.Client for unit tests. It
// records method calls and delegates to overridable function fields.
package herdrmock

import (
	"context"
	"sync"

	"github.com/kowloonzh/agenthub/internal/herdr"
)

// PromptCall records a PromptAgent invocation.
type PromptCall struct {
	Target string
	Text   string
}

// Client records calls and returns scripted results.
type Client struct {
	mu      sync.Mutex
	Methods []string
	Closes  []string // pane IDs passed to ClosePane
	Prompts []PromptCall
	Starts  []herdr.StartAgentRequest

	SnapshotFn  func(ctx context.Context) (*herdr.Snapshot, error)
	LayoutFn    func(ctx context.Context, paneID string) (*herdr.Layout, error)
	SplitFn     func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error)
	SwapFn      func(ctx context.Context, source, target string) (*herdr.SwapResult, error)
	CloseFn     func(ctx context.Context, paneID string) error
	FocusFn     func(ctx context.Context, paneID string) error
	RatioFn     func(ctx context.Context, req herdr.SetSplitRatioRequest) error
	StartFn     func(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error)
	GetAgentFn  func(ctx context.Context, target string) (*herdr.AgentInfo, error)
	PromptFn    func(ctx context.Context, target, text string) (*herdr.AgentInfo, error)
	SubscribeFn func(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error)
}

func (c *Client) record(m string) {
	c.mu.Lock()
	c.Methods = append(c.Methods, m)
	c.mu.Unlock()
}

// Calls returns a copy of the recorded method names.
func (c *Client) Calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.Methods))
	copy(out, c.Methods)
	return out
}

func (c *Client) Snapshot(ctx context.Context) (*herdr.Snapshot, error) {
	c.record("snapshot")
	if c.SnapshotFn != nil {
		return c.SnapshotFn(ctx)
	}
	return nil, nil
}

func (c *Client) PaneLayout(ctx context.Context, paneID string) (*herdr.Layout, error) {
	c.record("layout")
	if c.LayoutFn != nil {
		return c.LayoutFn(ctx, paneID)
	}
	return nil, nil
}

func (c *Client) SplitPane(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
	c.record("split:" + string(req.Direction))
	if c.SplitFn != nil {
		return c.SplitFn(ctx, req)
	}
	return nil, nil
}

func (c *Client) SwapPanes(ctx context.Context, source, target string) (*herdr.SwapResult, error) {
	c.record("swap")
	if c.SwapFn != nil {
		return c.SwapFn(ctx, source, target)
	}
	return nil, nil
}

func (c *Client) ClosePane(ctx context.Context, paneID string) error {
	c.record("close")
	c.mu.Lock()
	c.Closes = append(c.Closes, paneID)
	c.mu.Unlock()
	if c.CloseFn != nil {
		return c.CloseFn(ctx, paneID)
	}
	return nil
}

func (c *Client) FocusPane(ctx context.Context, paneID string) error {
	c.record("focus")
	if c.FocusFn != nil {
		return c.FocusFn(ctx, paneID)
	}
	return nil
}

func (c *Client) SetSplitRatio(ctx context.Context, req herdr.SetSplitRatioRequest) error {
	c.record("ratio")
	if c.RatioFn != nil {
		return c.RatioFn(ctx, req)
	}
	return nil
}

func (c *Client) StartAgent(ctx context.Context, req herdr.StartAgentRequest) (*herdr.AgentInfo, error) {
	c.record("start")
	c.mu.Lock()
	c.Starts = append(c.Starts, req)
	c.mu.Unlock()
	if c.StartFn != nil {
		return c.StartFn(ctx, req)
	}
	return nil, nil
}

// StartCalls returns a copy of the recorded start requests.
func (c *Client) StartCalls() []herdr.StartAgentRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]herdr.StartAgentRequest, len(c.Starts))
	copy(out, c.Starts)
	return out
}

func (c *Client) GetAgent(ctx context.Context, target string) (*herdr.AgentInfo, error) {
	c.record("get")
	if c.GetAgentFn != nil {
		return c.GetAgentFn(ctx, target)
	}
	// Sensible default: the agent is already interactive-ready.
	return &herdr.AgentInfo{Name: target, InteractiveReady: true}, nil
}

func (c *Client) PromptAgent(ctx context.Context, target, text string) (*herdr.AgentInfo, error) {
	c.record("prompt")
	c.mu.Lock()
	c.Prompts = append(c.Prompts, PromptCall{Target: target, Text: text})
	c.mu.Unlock()
	if c.PromptFn != nil {
		return c.PromptFn(ctx, target, text)
	}
	return nil, nil
}

// PromptCalls returns a copy of the recorded prompt calls.
func (c *Client) PromptCalls() []PromptCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]PromptCall, len(c.Prompts))
	copy(out, c.Prompts)
	return out
}

func (c *Client) Subscribe(ctx context.Context, subs []herdr.Subscription) (herdr.SubscriptionHandle, error) {
	c.record("subscribe")
	if c.SubscribeFn != nil {
		return c.SubscribeFn(ctx, subs)
	}
	return nil, nil
}

func (c *Client) Close() error { return nil }

// Subscription is an in-memory herdr.SubscriptionHandle for tests.
type Subscription struct {
	ch        chan herdr.Event
	closeOnce sync.Once
}

// NewSubscription returns an empty subscription.
func NewSubscription() *Subscription {
	return &Subscription{ch: make(chan herdr.Event, 64)}
}

// Events implements herdr.SubscriptionHandle.
func (s *Subscription) Events() <-chan herdr.Event { return s.ch }

// Close closes the event channel so consumers exit.
func (s *Subscription) Close() error {
	s.closeOnce.Do(func() { close(s.ch) })
	return nil
}

// Emit sends an event into the subscription channel.
func (s *Subscription) Emit(e herdr.Event) { s.ch <- e }
