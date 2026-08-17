# AgentHub

[中文文档](README.md)

AgentHub is a single-binary TUI that broadcasts the same text message to one to
four active coding agents running in [Herdr](https://github.com/openai/herdr)
panes. v2 defines 1–8 candidate agents (Codex, Claude Code, pi, ...) and lets
you enable up to four at runtime from a persistent mouse-card control bar — no
restarts, no keyboard shortcuts.

![AgentHub v2 running in real Herdr and Ghostty](docs/images/agenthub-v2-ghostty.png)

Launched inside the only pane of a Herdr tab, it turns that pane into a bottom
input area (control bar + compact Composer) and tiles 1–4 agent panes above it
in a canonical BSP layout:

```text
┌──────────────────────┬──────────────────────┐
│  A                   │  B                   │
├──────────────────────┤                      │
│  C                   │                      │  ← 2/3/4 agent tiles
├──────────────────────┴──────────────────────┤
│ AgentHub [✓ Codex ●] [□ pi]                 │  ← persistent mouse control bar
│ › message                                    │
└─────────────────────────────────────────────┘
```

## Installation

### Prebuilt Binary (recommended)

Download the archive for your OS and CPU from the
[GitHub Releases](https://github.com/kowloonzh/agenthub/releases) page, for
example:

```text
agenthub_v2.0.0_darwin_amd64.tar.gz
agenthub_v2.0.0_darwin_arm64.tar.gz
agenthub_v2.0.0_linux_amd64.tar.gz
agenthub_v2.0.0_linux_arm64.tar.gz
```

Linux amd64 example:

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v2.0.0/agenthub_v2.0.0_linux_amd64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v2.0.0_linux_amd64/agenthub /usr/local/bin/agenthub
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

## Prerequisites

- Linux / macOS (v2 targets Unix platforms)
- The agent CLIs you configure are installed and logged in (default: Codex CLI
  and Claude Code CLI)
- Herdr running (AgentHub uses the socket pointed to by `HERDR_SOCKET_PATH`)
- Launched when the current Herdr tab has exactly one pane

## Configuration

Without `--config`, AgentHub reads `$HOME/.agenthub/config.toml`. If it does
not exist, the built-in default (Codex + Claude Code) is used. An explicit
`--config` always takes priority.

A file named by `--config` that does not exist fails immediately; a discovered
file that fails to parse or validate also fails hard — never a silent fallback
to defaults. The config is TOML with schema `version = 1`:

For AI-assisted setup, ask the agent to run `agenthub --help`. Its “AI Agent
configuration prompt” explains what to ask, where to write the file, TOML and
security rules, and how to validate the result.

```toml
version = 1

# Optional; 1–4 distinct ids. When absent: a single definition starts itself,
# two or more default to the first two.
initial_agents = ["codex", "claude"]

startup_timeout = "45s"
prompt_timeout = "30s"

[[agents]]
id = "codex"
label = "Codex"
kind = "codex"
args = []

[[agents]]
id = "claude"
label = "Claude"
kind = "claude"
args = []

[[agents]]
id = "codex-deepseek"
label = "codex-deepseek"
kind = "codex"
args = ["--profile", "deepseek"]

[[agents]]
id = "pi"
label = "pi"
kind = "pi"
args = []
```

Notes:

- 1–8 candidate `[[agents]]` with unique ids; 0 or 9 are rejected before Herdr
  is connected. `initial_agents` and the runtime active set remain limited to
  1–4 members.
- Only the currently **active** agents are launched at runtime; inactive
  definitions (e.g. codex-deepseek, pi) are never pre-launched — click their
  card to start them on demand. Runtime enable/disable is never written back
  to the config file.
- `args` are passed verbatim as a string array to `agent.start`: no shell, no
  `$HOME`/`~` expansion, no quotes, pipes, `&&`, or globs. Never put tokens or
  secrets in args.
- Unknown fields, invalid/duplicate ids, invalid durations, or
  `initial_agents` referencing undefined ids all fail before Herdr is
  connected.
- Validate a config without touching Herdr:

```bash
agenthub --config ./testdata/example-config.toml --check-config
# prints: config source / agent count / initial_agents (catalog order)
```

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
2. Run `agenthub` in the shell of that pane (optionally with `--config <path>`).
3. The bottom becomes the input area; the initial agents (default: the first
   two definitions) tile above.

Startup constraints: `HERDR_ENV=1`, `HERDR_SOCKET_PATH`, `HERDR_WORKSPACE_ID`,
`HERDR_TAB_ID`, and `HERDR_PANE_ID` must all be set, the current tab must have
exactly one pane, and its ID must equal `HERDR_PANE_ID`. AgentHub exits with an
error without touching the layout when these are not met.

## Mouse-Card Control Bar

Line 1 is the persistent control bar showing **all** configured agents:

```text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]
```

- `✓` marks an active agent, `□` an inactive one; the colored dot reflects the
  Herdr status (idle/working/blocked/done, ...). No persistent status text.
- **Click anywhere on a card** to toggle: click an inactive card to enable,
  click an active card to disable. The mouse is the only agent-change entry
  point; there are no arrow/Space/function-key shortcuts — arrow keys, Space,
  and regular characters always edit the Composer text.
- An enable click immediately renders `✓` with a yellow pending dot. The dot
  turns green when the agent is ready; a failed start restores `□` and reports
  the error in the footer. Repeated clicks are ignored while pending.
- Disabling a `working`/`blocked` agent requires **two clicks**: the first
  click shows a "click again" confirmation in the footer, and the second click
  within 3 seconds closes it. No modal is shown.
- The last active agent cannot be disabled; the click is rejected with a
  message.
- Clicking a card never changes the Composer content, cursor, or keyboard
  focus.
- AgentHub renders on the Alt Screen: it draws from (0,0) of the source pane,
  the card row is fixed at local Y==0, and mouse coordinates match what you
  see on screen regardless of earlier output.

## Keys

| Input | Behavior |
|---|---|
| Enter | Broadcast the current text to all active agents |
| Shift+Enter | Insert a newline in the input box |
| Ctrl+C | Same as `/exit`: quit and clean up |
| `/exit` + Enter | Quit and clean up (no broadcast) |

- Blank input is not sent.
- `/exit anything` and unknown `/xxx` are broadcast as normal messages (only
  exact `strings.TrimSpace(text) == "/exit"` triggers the local exit).
  `/agents` is broadcast like any other message; no panel opens.
- Input history is kept in memory only, never persisted.

## Bottom TUI and Composer

The bottom source-pane layout rect targets about 7 rows and always contains the
control bar, Composer, and footer; Herdr dividers make the real PTY viewport two
rows shorter:

- Composer uses the compact Codex style: no borders, one solid background
  block filling the pane width.
- An empty input has one content row with one same-colour padding row above and
  below. Typing (including soft wrap) grows content to 3 rows, then scrolls.
- In the real 5-row viewport, padding is dropped bottom-first and then top so
  the control bar, input, and footer remain visible. Renderer-safe ASCII-space
  padding prevents the terminal from erasing the intended background.
- The `›` prompt appears only on the first visual line; continuation lines
  are indented with equal-width blanks.
- Typing, status changes, and broadcast results never push the control bar
  off the first line.

## Dynamic Layout

Active agents are labeled A, B, C, D in catalog order; the agent pane area is
always tiled in one of the canonical shapes:

```text
1 agent                2 agents

┌───────────┐         ┌─────┬─────┐
│     A     │         │  A  │  B  │
└───────────┘         └─────┴─────┘

3 agents              4 agents

┌───────┬───┐         ┌─────┬─────┐
│   A   │ B │         │  A  │  B  │
├───────┤   │         ├─────┼─────┤
│   C   │   │         │  C  │  D  │
└───────┴───┘         └─────┴─────┘
```

Layout changes use only process-preserving primitives (`pane.split`, `pane.swap`,
`pane.close`, `layout.set_split_ratio`) and **never `layout.apply`** (it creates
a replacement tab and loses the live PTY and scrollback). Enabling or disabling
an agent therefore never restarts the other still-active agents.

## Exit Semantics

`/exit` and Ctrl+C: stop accepting new broadcasts → close every Agent pane
created by this run (including uncommitted candidates) → AgentHub TUI exits →
the original pane restores to full screen → back to the shell. The current tab
is always kept; AgentHub never closes it or any pane in other tabs/workspaces.

## Broadcast Semantics

- A single message is submitted concurrently to all active agents; AgentHub
  only waits for Herdr's `agent.prompt` submission response, not for the
  agents to finish answering.
- Messages are processed FIFO; a failed submission on one side does not affect
  the others, and there is no automatic retry.
- Each batch uses the immutable target snapshot captured at submit time.
  Enable/disable transactions pause new submissions; already-accepted
  broadcasts complete against the old targets, and the new target combination
  only takes effect after the transaction commits — a single message is never
  sent to a mixed old/new target set.
- A failed enable (split/start/ready, ...) closes the candidate pane and keeps
  the old active set and targets; a failed disable keeps the target agent; if
  the close succeeded but the layout normalization fails afterwards, the
  closed instance is removed from the targets immediately and the app enters a
  degraded state with an actionable error.

## Scope and Limitations

AgentHub v2 does not include:

- Auto-starting Herdr from a plain terminal
- More than four active agent panes (up to eight candidate entries may be configured)
- Arbitrary executables (`command = "/path/to/custom-agent"` is unsupported;
  only Herdr `kind` + startup args)
- Shell parsing, variable expansion, or globbing of agent args
- Images / attachments / file uploads
- Aggregating or mirroring agent answers
- Session suspension, resume, or cross-switch conversation history
- Hot-reloading the config or persisting the TUI selection

AgentHub does not manage worktrees for agents nor interpret `AGENTS.md`; agents
start from the launch directory and work according to project rules
themselves. Disabling an agent terminates its current session.

## Common Errors

On startup failure, agenthub prints the reason and fix steps, then a
copy-paste "AI troubleshooting prompt" (including an environment probe).
Paste it verbatim to Codex / Claude Code / any AI assistant for a step-by-step
diagnosis.

- `agenthub must run inside a single-pane Herdr tab.` — The current tab has
  more than one pane; create a new empty tab and run again.
- `invalid config <path>: ...` — the config failed to parse or validate (the
  error includes the field location).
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
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --version
./bin/agenthub --config ./testdata/example-config.toml --check-config
python3 scripts/e2e-real.py --tab <isolated single-pane tab>   # real Herdr E2E
```

Layered verification evidence: [docs/e2e-evidence.md](docs/e2e-evidence.md).

## Docs

- v2 technical design: [docs/technical-design-v2.md](docs/technical-design-v2.md)
- v2 implementation plan: [docs/implementation-plan-v2.md](docs/implementation-plan-v2.md)
- v1 technical design: [docs/technical-design.md](docs/technical-design.md)
- v1 implementation plan: [docs/implementation-plan.md](docs/implementation-plan.md)
