// Package agents handles launching the two coding agents and tracking their
// display status. It does not restart agents or block broadcast on status.
package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
)

// GenerateRunID returns a short random hex string used to namespace agent
// names across runs.
func GenerateRunID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Names returns the Codex and Claude agent names for a run id.
func Names(runID string) (codex, claude string) {
	return "ah_" + runID + "_codex", "ah_" + runID + "_claude"
}

// StartSpec describes one agent to launch.
type StartSpec struct {
	Kind    domain.AgentKind
	Name    string
	PaneID  string
	Timeout time.Duration
}

// StartResult is the outcome for one agent.
type StartResult struct {
	Spec  StartSpec
	Agent *herdr.AgentInfo
	Err   error
}

// StartAll launches every spec concurrently and waits for each to become
// interactive-ready (Herdr's agent.start returns as soon as the process
// launches; readiness is confirmed by polling agent.get until
// interactive_ready is true or the timeout elapses). It returns results plus a
// non-nil error if any agent failed to start or become ready.
func StartAll(ctx context.Context, client herdr.Client, specs []StartSpec) ([]StartResult, error) {
	results := make([]StartResult, len(specs))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error

	for i := range specs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			spec := specs[i]
			timeout := spec.Timeout
			if timeout <= 0 {
				timeout = 30 * time.Second
			}

			info, err := startWithRetry(ctx, client, spec, timeout)
			if err == nil {
				info, err = waitReady(ctx, client, spec, info, timeout)
			}

			mu.Lock()
			results[i] = StartResult{Spec: spec, Agent: info, Err: err}
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("start %s: %w", spec.Name, err)
			}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	return results, firstErr
}

// startWithRetry calls agent.start, retrying transient agent_pane_busy errors
// (a freshly split pane's shell is not yet at its interactive prompt) until
// the timeout elapses.
func startWithRetry(ctx context.Context, client herdr.Client, spec StartSpec, timeout time.Duration) (*herdr.AgentInfo, error) {
	timeoutMS := timeout.Milliseconds()

	startCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	var lastErr error
	for {
		info, err := client.StartAgent(startCtx, herdr.StartAgentRequest{
			Name:      spec.Name,
			Kind:      string(spec.Kind),
			PaneID:    spec.PaneID,
			TimeoutMS: &timeoutMS,
		})
		if err == nil {
			return info, nil
		}
		lastErr = err
		if herdr.Code(err) != "agent_pane_busy" {
			return nil, err
		}
		select {
		case <-ticker.C:
		case <-startCtx.Done():
			return nil, fmt.Errorf("start %s: %w", spec.Name, lastErr)
		}
	}
}

// waitReady polls agent.get (by name, falling back to pane id) until the agent
// reports interactive_ready, or the timeout elapses.
func waitReady(ctx context.Context, client herdr.Client, spec StartSpec, info *herdr.AgentInfo, timeout time.Duration) (*herdr.AgentInfo, error) {
	if info != nil && info.InteractiveReady {
		return info, nil
	}

	target := spec.Name
	if info != nil && info.PaneID != "" {
		// Prefer pane id: it is the authoritative target before a name is
		// fully registered as an active named agent.
		target = info.PaneID
	}

	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	var last *herdr.AgentInfo
	for {
		got, err := client.GetAgent(pollCtx, target)
		if err == nil && got != nil {
			last = got
			if got.InteractiveReady {
				return got, nil
			}
		}
		select {
		case <-ticker.C:
		case <-pollCtx.Done():
			if last == nil {
				last = info
			}
			if last == nil {
				last = &herdr.AgentInfo{Name: spec.Name, PaneID: spec.PaneID}
			}
			return last, fmt.Errorf("agent %s did not become interactive-ready within %s", spec.Name, timeout)
		}
	}
}
