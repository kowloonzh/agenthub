// Command agenthub is a single-binary TUI that broadcasts one message to two
// coding agents running in Herdr panes.
package main

import (
	"os"

	"github.com/kowloonzh/agenthub/internal/cli"
	"github.com/kowloonzh/agenthub/internal/run"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version, run.Run))
}
