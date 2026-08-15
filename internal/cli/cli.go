// Package cli renders the command-line surface of agenthub: the usage text
// and startup diagnostics. When startup fails, it prints an actionable
// explanation plus a copy-paste prompt an AI assistant can use to walk the
// user through the fix.
package cli

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

// Category classifies a startup failure so the CLI can render targeted
// advice and a targeted AI prompt.
type Category int

const (
	// CatUnknown is any failure not otherwise classified.
	CatUnknown Category = iota
	// CatNotInHerdr means the process was launched outside a Herdr pane.
	CatNotInHerdr
	// CatEnvMissing means one or more HERDR_* environment variables are empty.
	CatEnvMissing
	// CatHerdrUnreachable means the Herdr socket could not be reached.
	CatHerdrUnreachable
	// CatStateMismatch means the env IDs do not match the live Herdr session.
	CatStateMismatch
	// CatNotSinglePane means the current tab has more than one pane.
	CatNotSinglePane
	// CatAgentStart means an agent failed to start in its new pane.
	CatAgentStart
)

func categorize(err error) Category {
	switch {
	case errors.Is(err, preflight.ErrNotInHerdr):
		return CatNotInHerdr
	case errors.Is(err, preflight.ErrNotSinglePane):
		return CatNotSinglePane
	}
	switch herdr.Code(err) {
	case "agent_pane_busy":
		return CatAgentStart
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "HERDR_") && strings.Contains(msg, "is empty"):
		return CatEnvMissing
	case strings.Contains(msg, "connect to herdr"):
		return CatHerdrUnreachable
	case strings.Contains(msg, "herdr snapshot"):
		return CatHerdrUnreachable
	case strings.Contains(msg, "did not become interactive-ready"):
		return CatAgentStart
	case strings.Contains(msg, "not found in snapshot"),
		strings.Contains(msg, "does not match"),
		strings.Contains(msg, "no layout for tab"):
		return CatStateMismatch
	}
	return CatUnknown
}

// probe is a snapshot of the launch environment used to enrich diagnostics.
type probe struct {
	env          map[string]string
	socketExists bool
	cwd          string
	osArch       string
}

// detect collects environment facts without side effects beyond reading.
func detect() probe {
	names := []string{
		"HERDR_ENV", "HERDR_SOCKET_PATH", "HERDR_WORKSPACE_ID",
		"HERDR_TAB_ID", "HERDR_PANE_ID",
	}
	env := make(map[string]string, len(names))
	for _, n := range names {
		env[n] = os.Getenv(n)
	}
	p := probe{env: env, osArch: runtime.GOOS + "/" + runtime.GOARCH}
	if sp := env["HERDR_SOCKET_PATH"]; sp != "" {
		_, err := os.Stat(sp)
		p.socketExists = err == nil
	}
	if cwd, err := os.Getwd(); err == nil {
		p.cwd = cwd
	}
	return p
}

// RenderError formats a startup failure for stderr: the raw error, a plain
// explanation with fix steps, and a copy-paste prompt for an AI assistant.
func RenderError(err error) string {
	return renderError(err, detect())
}

func renderError(err error, p probe) string {
	if err == nil {
		return ""
	}
	cat := categorize(err)
	var b strings.Builder
	fmt.Fprintf(&b, "agenthub: %v\n\n", err)
	b.WriteString("✖ " + explain(cat) + "\n\n")
	b.WriteString("你可以尝试:\n")
	for _, s := range steps(cat) {
		fmt.Fprintf(&b, "  • %s\n", s)
	}
	b.WriteString("\n" + promptBlock(cat, err, p))
	return b.String()
}

func explain(cat Category) string {
	switch cat {
	case CatNotInHerdr:
		return "当前 shell 不在 Herdr 管理的 pane 内，或 HERDR_ENV 环境变量未被注入。"
	case CatEnvMissing:
		return "一个或多个 HERDR_* 环境变量为空，说明 Herdr 没有把这个 shell 当作其 pane。"
	case CatHerdrUnreachable:
		return "无法连接到 Herdr 的控制 socket：Herdr 未运行、socket 路径不对，或权限不足。"
	case CatStateMismatch:
		return "环境变量里的 workspace/tab/pane ID 与 Herdr 当前会话不匹配（例如跨会话复用了旧 shell）。"
	case CatNotSinglePane:
		return "当前 tab 包含多个 pane；AgentHub 要求从一个单 pane 的 tab 启动。"
	case CatAgentStart:
		return "Agent 启动失败：通常是 Codex 或 Claude Code CLI 未安装、未登录，或 pane shell 尚未就绪。"
	default:
		return "启动失败，具体原因见上面的错误信息。"
	}
}

func steps(cat Category) []string {
	switch cat {
	case CatNotInHerdr:
		return []string{
			"在 Herdr 中新建一个空 tab（或进入某个 pane 的 shell）",
			"确认 `echo $HERDR_ENV` 输出 1",
			"在该 pane 的 shell 中重新运行 `agenthub`",
		}
	case CatEnvMissing:
		return []string{
			"确认 Herdr 正在运行，并且当前 shell 是 Herdr 创建/管理的 pane",
			"在 shell 里执行 `env | grep HERDR` 查看哪些变量缺失",
			"若全部缺失，说明你不在 Herdr pane 内，从 Herdr 里新开一个 tab 再试",
		}
	case CatHerdrUnreachable:
		return []string{
			"确认 Herdr 已启动：`herdr --version`（或你的 Herdr 启动命令）",
			"检查 socket 路径：`echo $HERDR_SOCKET_PATH`",
			"确认该路径存在且当前用户可读写：`ls -l \"$HERDR_SOCKET_PATH\"`",
		}
	case CatStateMismatch:
		return []string{
			"在一个新开的 Herdr tab 中重新运行 `agenthub`（不要在旧会话残留的 shell 里跑）",
			"若问题持续，在新 tab 里执行 `env | grep HERDR` 并对比报错信息",
		}
	case CatNotSinglePane:
		return []string{
			"新建一个空 tab：Herdr 中通常是 Ctrl+T（或对应快捷键）",
			"或在当前 tab 关闭多余 pane，只保留一个",
			"在仅剩的那个 pane 的 shell 中重新运行 `agenthub`",
		}
	case CatAgentStart:
		return []string{
			"确认 Codex 与 Claude Code CLI 均已安装：`codex --version`、`claude --version`",
			"确认均已登录：`codex login`、`claude login`",
			"若报错提到 pane 未就绪（agent_pane_busy），直接重试即可",
		}
	default:
		return []string{
			"把下方「诊断提示词」复制给任意 AI 助手，让它帮你分析",
		}
	}
}

// promptBlock renders the copy-paste block for an AI assistant, including a
// probe of the actual environment so the prompt is self-contained.
func promptBlock(cat Category, err error, p probe) string {
	var b strings.Builder
	b.WriteString("──────────────── 给 AI 的诊断提示词（原样复制） ────────────────\n")
	b.WriteString("你是 Linux 终端与 Herdr（https://github.com/openai/herdr）的排障专家。\n")
	b.WriteString("AgentHub 是一个单二进制 TUI，会在 Herdr pane 中同时启动 Codex 与\n")
	b.WriteString("Claude Code 并把同一条消息广播给两者。\n\n")
	fmt.Fprintf(&b, "我运行 `agenthub` 时报错：\n  %s\n\n", err)
	b.WriteString("环境探测：\n")
	for _, n := range []string{"HERDR_ENV", "HERDR_SOCKET_PATH", "HERDR_WORKSPACE_ID", "HERDR_TAB_ID", "HERDR_PANE_ID"} {
		v := p.env[n]
		if v == "" {
			v = "(空)"
		}
		fmt.Fprintf(&b, "  %s=%s\n", n, v)
	}
	fmt.Fprintf(&b, "  socket 文件存在: %t\n", p.socketExists)
	fmt.Fprintf(&b, "  系统: %s\n", p.osArch)
	if p.cwd != "" {
		fmt.Fprintf(&b, "  当前目录: %s\n", p.cwd)
	}
	b.WriteString("\n请定位失败原因，并给我可直接执行的修复步骤（每条注明它解决了什么）。\n")
	b.WriteString("──────────────────────────────────────────────────────────────")
	return b.String()
}

// Usage returns the full help text for stdout (--help) and stderr (bad flags).
func Usage(version string) string {
	return fmt.Sprintf(`agenthub %s

单二进制 TUI：把同一条消息同时广播给运行在 Herdr pane 中的两个编码 Agent
（Codex 与 Claude Code）。

用法:
  agenthub               在 Herdr tab 的单 pane 内启动 TUI
  agenthub --version     打印版本并退出
  agenthub --help        显示本帮助

环境变量（由 Herdr 注入，无需手动设置）:
  HERDR_ENV              必须为 "1"，表示当前 shell 在 Herdr 管理的 pane 内
  HERDR_SOCKET_PATH      Herdr 控制 socket 的路径
  HERDR_WORKSPACE_ID     当前 workspace ID
  HERDR_TAB_ID           当前 tab ID
  HERDR_PANE_ID          当前 pane ID

启动前置条件:
  1. Herdr 正在运行，且当前 shell 在 Herdr 的 pane 内
  2. 当前 tab 恰好只有一个 pane（agenthub 会把它改造成上下布局）
  3. 已安装并登录 Codex CLI 与 Claude Code CLI

按键:
  Enter         广播当前文本给 Codex 与 Claude Code
  Shift+Enter   在输入框中插入换行
  Ctrl+C        退出并清理（与 /exit 相同）
  /exit         退出并清理（不广播）

退出语义:
  /exit 或 Ctrl+C → 停止广播 → 关闭 Claude/Codex pane → 恢复原始 pane
  → 回到 shell。当前 tab 始终保留。

排障:
  启动失败时，agenthub 会输出「诊断提示词」。把它原样复制给任意 AI 助手
  （Codex、Claude Code、ChatGPT 等），即可获得逐步排查方案。
`, version)
}
