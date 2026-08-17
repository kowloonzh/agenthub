// Package run is the process entry point: it reads the Herdr environment,
// connects the socket client, orchestrates startup, runs the TUI, and cleans
// up on exit.
package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/kowloonzh/agenthub/internal/app"
	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/preflight"
	"github.com/kowloonzh/agenthub/internal/tui"
)

// Run is the real entry point. It returns nil on normal exit and a non-nil
// error otherwise. The caller (cli) has already loaded and validated cfg.
func Run(cfg *config.Config) error {
	env := preflight.Env{
		HerdrEnv:    os.Getenv("HERDR_ENV"),
		SocketPath:  os.Getenv("HERDR_SOCKET_PATH"),
		WorkspaceID: os.Getenv("HERDR_WORKSPACE_ID"),
		TabID:       os.Getenv("HERDR_TAB_ID"),
		PaneID:      os.Getenv("HERDR_PANE_ID"),
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	env.CWD = cwd

	// Minimal pre-dial checks; full preflight happens inside app.Setup.
	if env.HerdrEnv != "1" {
		return preflight.ErrNotInHerdr
	}
	if env.SocketPath == "" {
		return errors.New("HERDR_SOCKET_PATH is empty")
	}

	client, err := herdr.New(env.SocketPath, config.MessageSizeLimit)
	if err != nil {
		return fmt.Errorf("connect to herdr: %w", err)
	}
	defer client.Close()

	a := app.New(client, env, cfg)
	if err := a.Setup(context.Background()); err != nil {
		return err
	}

	return runTUI(a)
}

func runTUI(a *app.App) error {
	model := appModel{inner: tui.New(domain.StateReady, a.Catalog(), a.ActiveAgents()), app: a}
	p := tea.NewProgram(model, tea.WithoutSignalHandler())

	// Bridge broadcast results to the TUI.
	go func() {
		for r := range a.Results() {
			p.Send(tui.BroadcastResultMsg{Result: r})
		}
	}()

	// Bridge slot status to the TUI.
	a.SetStatusCallback(func(u domain.AgentStatusUpdate) {
		p.Send(tui.AgentStatusMsg{Update: u})
	})

	// SIGINT/SIGTERM/SIGHUP all route through the same cleanup path.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for range sigCh {
			p.Send(tui.QuitMsg{})
		}
	}()

	if _, err := p.Run(); err != nil {
		return err
	}
	signal.Stop(sigCh)

	// Shutdown is idempotent; the QuitMsg path already ran it, so this returns
	// any cleanup error without doing extra work.
	return a.Shutdown()
}
