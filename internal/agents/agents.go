// Package agents launches coding agents in Herdr panes and tracks their
// display status. Kinds are plain strings: the package never assumes a fixed
// Codex/Claude identity, so two agents with the same kind but different IDs
// and args run independently.
package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/kowloonzh/agenthub/internal/herdr"
)

// GenerateRunID returns a short random hex string used to namespace runtime
// names across runs.
func GenerateRunID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// AgentToken derives the name token for an agent definition. Short IDs are
// used verbatim so evidence stays readable; long IDs are shortened to a
// bounded, collision-safe token. The token never depends on spatial position.
func AgentToken(agentID string) string {
	if len(agentID) <= 14 {
		return agentID
	}
	h := fnv4hex(agentID)
	return agentID[:10] + "-" + h
}

// RuntimeName derives the Herdr agent name for one instance of an agent
// definition: "ah_<runid>_<token>_g<generation>". The name only depends on
// the definition ID and the generation, never on the current pane position.
func RuntimeName(runID, agentID string, generation uint64) string {
	return fmt.Sprintf("ah_%s_%s_g%d", runID, AgentToken(agentID), generation)
}

// fnv4hex returns 4 hex chars of the FNV-1a hash of s.
func fnv4hex(s string) string {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return fmt.Sprintf("%04x", h&0xffff)
}

// StartSpec describes one agent to launch.
type StartSpec struct {
	Kind    string
	Name    string
	PaneID  string
	Args    []string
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
// the timeout elapses. Args are copied defensively so later caller mutation
// cannot change an in-flight request.
func startWithRetry(ctx context.Context, client herdr.Client, spec StartSpec, timeout time.Duration) (*herdr.AgentInfo, error) {
	timeoutMS := timeout.Milliseconds()

	startCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	var lastErr error
	for {
		req := herdr.StartAgentRequest{
			Name:      spec.Name,
			Kind:      spec.Kind,
			PaneID:    spec.PaneID,
			Args:      append([]string(nil), spec.Args...),
			TimeoutMS: &timeoutMS,
		}
		info, err := client.StartAgent(startCtx, req)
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
