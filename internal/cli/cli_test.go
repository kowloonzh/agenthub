package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/preflight"
)

func testProbe() probe {
	return probe{
		env: map[string]string{
			"HERDR_ENV":          "1",
			"HERDR_SOCKET_PATH":  "/tmp/herdr.sock",
			"HERDR_WORKSPACE_ID": "ws-1",
			"HERDR_TAB_ID":       "tab-1",
			"HERDR_PANE_ID":      "pane-1",
		},
		socketExists: true,
		cwd:          "/tmp",
		osArch:       "linux/amd64",
	}
}

func TestCategorize(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Category
	}{
		{"not in herdr", preflight.ErrNotInHerdr, CatNotInHerdr},
		{"not single pane sentinel", fmt.Errorf("%w: tab %q has 3 panes", preflight.ErrNotSinglePane, "tab-1"), CatNotSinglePane},
		{"socket path empty", errors.New("HERDR_SOCKET_PATH is empty"), CatEnvMissing},
		{"workspace id empty", errors.New("HERDR_WORKSPACE_ID is empty"), CatEnvMissing},
		{"connect to herdr", fmt.Errorf("connect to herdr: dial unix /tmp/herdr.sock: no such file"), CatHerdrUnreachable},
		{"herdr snapshot", fmt.Errorf("herdr snapshot: dial unix /tmp/herdr.sock: connect: connection refused"), CatHerdrUnreachable},
		{"workspace not found", errors.New(`workspace "ws-x" not found in snapshot`), CatStateMismatch},
		{"tab not found", errors.New(`tab "tab-x" not found in snapshot`), CatStateMismatch},
		{"no layout", errors.New(`no layout for tab "tab-x"`), CatStateMismatch},
		{"pane mismatch", errors.New(`single pane "pane-2" does not match HERDR_PANE_ID "pane-1"`), CatStateMismatch},
		{"agent busy", fmt.Errorf("start agent-abc: %w", &herdr.Error{Code: "agent_pane_busy", Message: "not an available shell"}), CatAgentStart},
		{"agent not ready", errors.New("agent agent-abc did not become interactive-ready within 30s"), CatAgentStart},
		{"unknown", errors.New("something else broke"), CatUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := categorize(c.err); got != c.want {
				t.Errorf("categorize(%v) = %d, want %d", c.err, got, c.want)
			}
		})
	}
}

func TestRenderErrorStructure(t *testing.T) {
	out := renderError(fmt.Errorf("connect to herdr: dial unix /tmp/x.sock: no such file"), testProbe())
	for _, want := range []string{
		"agenthub: connect to herdr",
		"✖",
		"你可以尝试",
		"给 AI 的诊断提示词",
		"HERDR_ENV=1",
		"HERDR_SOCKET_PATH=/tmp/herdr.sock",
		"socket 文件存在: true",
		"系统: linux/amd64",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(out, "agenthub:") {
		t.Errorf("output should start with the raw error, got:\n%s", out)
	}
}

func TestRenderErrorNil(t *testing.T) {
	if out := RenderError(nil); out != "" {
		t.Errorf("RenderError(nil) = %q, want empty", out)
	}
}

func TestRenderErrorUnknownHasAIBlock(t *testing.T) {
	out := renderError(errors.New("weird failure"), testProbe())
	if !strings.Contains(out, "给 AI 的诊断提示词") {
		t.Errorf("unknown error should still render the AI prompt block:\n%s", out)
	}
}

func TestUsageSections(t *testing.T) {
	u := Usage("v9.9.9")
	for _, want := range []string{
		"agenthub v9.9.9",
		"环境变量（由 Herdr 注入",
		"HERDR_SOCKET_PATH",
		"启动前置条件",
		"按键",
		"退出语义",
		"排障",
		"--version",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("usage missing %q:\n%s", want, u)
		}
	}
}
