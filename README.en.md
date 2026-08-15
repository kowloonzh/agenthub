# AgentHub

[中文文档](README.md)

AgentHub is a single-binary TUI that broadcasts the same text message to two
coding agents — [Codex](https://github.com/openai/codex) and Claude Code —
running in [Herdr](https://github.com/openai/herdr) panes.

![AgentHub broadcasting a message to Codex and Claude Code](docs/images/agenthub-screenshot.png)

Launched inside the only pane of a Herdr tab, it turns that pane into a bottom
input area and creates two panes above it, one running Codex and one running
Claude Code:

```text
┌────────────────────────┬────────────────────────┐
│ Codex                  │ Claude Code            │
├────────────────────────┴────────────────────────┤
│ AgentHub TUI                                    │
│ > message                                       │
└─────────────────────────────────────────────────┘
```

## Installation

### Prebuilt Binary (recommended)

Download the archive for your OS and CPU from the
[GitHub Releases](https://github.com/kowloonzh/agenthub/releases) page, for
example:

```text
agenthub_v1.0.0_darwin_amd64.tar.gz
agenthub_v1.0.0_darwin_arm64.tar.gz
agenthub_v1.0.0_linux_amd64.tar.gz
agenthub_v1.0.0_linux_arm64.tar.gz
agenthub_v1.0.0_windows_amd64.tar.gz
agenthub_v1.0.0_windows_arm64.tar.gz
```

Linux amd64 example:

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v1.0.0/agenthub_v1.0.0_linux_amd64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v1.0.0_linux_amd64/agenthub /usr/local/bin/agenthub
```

macOS Apple Silicon example:

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v1.0.0/agenthub_v1.0.0_darwin_arm64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v1.0.0_darwin_arm64/agenthub /usr/local/bin/agenthub
```

Every release ships a `checksums.txt` for SHA256 verification.

### Build From Source

Requires Go 1.26+:

```bash
git clone https://github.com/kowloonzh/agenthub.git
cd agenthub

go test ./...
go build -o agenthub ./cmd/agenthub
```

Install to `~/go/bin` (make sure it is on your `PATH`):

```bash
go install ./cmd/agenthub
```

Once published to GitHub you can also install the latest version directly:

```bash
go install github.com/kowloonzh/agenthub/cmd/agenthub@latest
```

Or copy to a system directory:

```bash
sudo install -m 0755 agenthub /usr/local/bin/agenthub
```

## Prerequisites

- Linux / macOS (v1 targets Unix platforms)
- Codex CLI and Claude Code CLI installed and logged in
- Herdr running (AgentHub uses the socket pointed to by `HERDR_SOCKET_PATH`)
- Launched when the current Herdr tab has exactly one pane

## Build

```bash
go build -o ./bin/agenthub ./cmd/agenthub
```

With a version stamp:

```bash
go build -ldflags "-X main.version=$(git describe --tags --always 2>/dev/null || echo dev)" -o ./bin/agenthub ./cmd/agenthub
```

## Run

1. Create a new empty tab in Herdr (or confirm the current tab has one pane).
2. Run `agenthub` in the shell of that pane.
3. The bottom becomes the input area; the two panes above start Codex and
   Claude Code.

Startup constraints: `HERDR_ENV=1`, `HERDR_SOCKET_PATH`, `HERDR_WORKSPACE_ID`,
`HERDR_TAB_ID`, and `HERDR_PANE_ID` must all be set, the current tab must have
exactly one pane, and its ID must equal `HERDR_PANE_ID`. AgentHub exits with an
error without touching the layout when these are not met.

## Keys

| Input | Behavior |
|---|---|
| Enter | Broadcast the current text to Codex and Claude Code |
| Shift+Enter | Insert a newline in the input box |
| Ctrl+C | Same as `/exit`: quit and clean up |
| `/exit` + Enter | Quit and clean up (no broadcast) |

- Blank input is not sent.
- `/exit anything` is broadcast as a normal message (only
  `strings.TrimSpace(text) == "/exit"` triggers exit).
- Input history is kept in memory only, never persisted.

## Exit Semantics

`/exit` and Ctrl+C: stop accepting new broadcasts → close the Claude pane →
close the Codex pane → AgentHub TUI exits → the original pane restores to full
screen → back to the shell. The current tab is always kept; AgentHub never
closes it.

## Broadcast Semantics

- A single message is submitted to both agents concurrently; AgentHub only
  waits for Herdr's `agent.prompt` submission response, not for the agents to
  finish answering.
- Messages are processed FIFO; a failed submission on one side does not affect
  the other, and there is no automatic retry.

## Scope and Limitations

v1 does not include:

- Auto-starting Herdr from a plain terminal
- Arbitrary agent counts (fixed Codex + Claude Code)
- User configuration files
- Images / attachments / file uploads
- Aggregating or mirroring agent answers
- Automatic Git worktree creation or `AGENTS.md` parsing

AgentHub does not manage worktrees for agents nor interpret `AGENTS.md`; both
agents start from the launch directory and work according to project rules
themselves.

## Common Errors

On startup failure, agenthub prints the reason and fix steps, then a
copy-paste "AI troubleshooting prompt" (including an environment probe).
Paste it verbatim to Codex / Claude Code / any AI assistant for a step-by-step
diagnosis.

- `agenthub must run inside a single-pane Herdr tab.` — The current tab has
  more than one pane; create a new empty tab and run again.
- `HERDR_SOCKET_PATH is empty` — Not inside a Herdr pane, or env vars were not
  injected.
- `connect to herdr: ...` — Herdr is not running or the socket path is
  unreachable.
- `agent_pane_busy: ... not an available shell` — The new pane's shell is not
  ready yet; just retry.

## Verification

```bash
go test -race ./...
go vet ./...
go build ./cmd/agenthub
```

Layered verification evidence: [docs/e2e-evidence.md](docs/e2e-evidence.md).

## Docs

- Technical design: [docs/technical-design.md](docs/technical-design.md)
- Implementation plan: [docs/implementation-plan.md](docs/implementation-plan.md)
