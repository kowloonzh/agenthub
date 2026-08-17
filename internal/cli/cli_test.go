package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kowloonzh/agenthub/internal/config"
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

// ---- v2 CLI surface ----

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		want    Options
		wantErr bool
	}{
		{"empty", nil, Options{}, false},
		{"config flag", []string{"--config", "/x.toml"}, Options{ConfigPath: "/x.toml"}, false},
		{"config equals", []string{"--config=/x.toml"}, Options{ConfigPath: "/x.toml"}, false},
		{"check config", []string{"--check-config"}, Options{CheckConfig: true}, false},
		{"config with check", []string{"--config", "/x.toml", "--check-config"}, Options{ConfigPath: "/x.toml", CheckConfig: true}, false},
		{"help", []string{"--help"}, Options{ShowHelp: true}, false},
		{"help short", []string{"-h"}, Options{ShowHelp: true}, false},
		{"version", []string{"--version"}, Options{ShowVersion: true}, false},
		{"unknown flag", []string{"--bogus"}, Options{}, true},
		{"positional arg", []string{"stray"}, Options{}, true},
		{"config missing value", []string{"--config"}, Options{}, true},
		{"config empty value", []string{"--config="}, Options{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseArgs(%v) = %+v, want %+v", tc.args, got, tc.want)
			}
		})
	}
}

const fixture4 = `version = 1
initial_agents = ["codex", "claude"]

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
`

func writeFixture(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckConfigValidFixture(t *testing.T) {
	p := writeFixture(t, fixture4)
	var buf bytes.Buffer
	if err := CheckConfig(p, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"config source: " + p,
		"agents: 4",
		"initial_agents: codex, claude",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("check-config output missing %q:\n%s", want, out)
		}
	}
}

func TestCheckConfigBuiltin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var buf bytes.Buffer
	if err := CheckConfig("", &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"config source: builtin", "agents: 2", "initial_agents: codex, claude"} {
		if !strings.Contains(out, want) {
			t.Fatalf("builtin output missing %q:\n%s", want, out)
		}
	}
}

func TestCheckConfigInvalidFailsWithFieldError(t *testing.T) {
	p := writeFixture(t, "version = 1\n[[agents]]\nid = \"codex\"\nkind = \"codex\"\n[[agents]]\nid = \"codex\"\nkind = \"claude\"\n")
	var buf bytes.Buffer
	err := CheckConfig(p, &buf)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "duplicate id") || !strings.Contains(err.Error(), p) {
		t.Fatalf("error should mention field and path: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("no partial output expected on failure, got %q", buf.String())
	}
}

func TestCheckConfigMissingFileFails(t *testing.T) {
	var buf bytes.Buffer
	if err := CheckConfig("/no/such/config.toml", &buf); err == nil {
		t.Fatal("expected error for missing config")
	}
}

func TestUsageDocumentsV2FlagsAndAgents(t *testing.T) {
	u := Usage("v2.0.0")
	for _, want := range []string{
		"--config",
		"--check-config",
		"Agent 卡片",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("usage missing %q:\n%s", want, u)
		}
	}
	if !strings.Contains(u, "$HOME/.agenthub/config.toml") {
		t.Fatalf("usage must document the default ~/.agenthub path:\n%s", u)
	}
	for _, old := range []string{"$XDG_CONFIG_HOME/agenthub/config.toml", "$HOME/.config/agenthub/config.toml"} {
		if strings.Contains(u, old) {
			t.Fatalf("usage still documents old config path %q:\n%s", old, u)
		}
	}
	for _, want := range []string{"1～8 个 [[agents]]", "同时活动最多 4 个"} {
		if !strings.Contains(u, want) {
			t.Errorf("usage missing catalog/active distinction %q:\n%s", want, u)
		}
	}
}

func TestUsageIncludesAIAgentConfigPrompt(t *testing.T) {
	u := Usage("v2.0.0")
	for _, want := range []string{
		"给 AI Agent 的配置提示词",
		"$HOME/.agenthub/config.toml",
		"1～8 个 [[agents]]",
		"kind",
		"args",
		"initial_agents",
		"agenthub --check-config",
		"不要猜测凭据",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("AI config prompt missing %q:\n%s", want, u)
		}
	}
}

func TestRunDispatchesToExecWithValidConfig(t *testing.T) {
	p := writeFixture(t, fixture4)
	var execSource string
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--config", p}, &stdout, &stderr, "v2.0.0", func(cfg *config.Config) error {
		execSource = cfg.Source
		return nil
	})
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	if execSource != p {
		t.Fatalf("exec received config from %q, want %q", execSource, p)
	}
}

func TestRunConfigErrorFailsBeforeExec(t *testing.T) {
	execCalled := false
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--config", "/no/such/config.toml"}, &stdout, &stderr, "v2.0.0", func(cfg *config.Config) error {
		execCalled = true
		return nil
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if execCalled {
		t.Fatal("exec must not run when configuration is invalid")
	}
	if !strings.Contains(stderr.String(), "invalid config") {
		t.Fatalf("stderr should mention invalid config: %s", stderr.String())
	}
}

func TestRunCheckConfigNeverCallsExec(t *testing.T) {
	execCalled := false
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--config", writeFixture(t, fixture4), "--check-config"}, &stdout, &stderr, "v2.0.0", func(cfg *config.Config) error {
		execCalled = true
		return nil
	})
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	if execCalled {
		t.Fatal("--check-config must not execute the run path")
	}
}
