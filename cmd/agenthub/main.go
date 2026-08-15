// Command agenthub is a single-binary TUI that broadcasts one message to two
// coding agents running in Herdr panes.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/kowloonzh/agenthub/internal/cli"
	"github.com/kowloonzh/agenthub/internal/run"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	if wantsHelp(os.Args[1:]) {
		fmt.Print(cli.Usage(version))
		return
	}

	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), cli.Usage(version))
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("agenthub " + version)
		return
	}

	if err := run.Run(); err != nil {
		fmt.Fprintln(os.Stderr, cli.RenderError(err))
		os.Exit(1)
	}
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "-help" || a == "--help" {
			return true
		}
	}
	return false
}
