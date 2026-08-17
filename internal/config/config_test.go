package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kowloonzh/agenthub/internal/domain"
)

const fixture4 = `version = 1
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
`

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuiltinDefaultConfig(t *testing.T) {
	c, err := loadWithHome("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != "builtin" {
		t.Fatalf("source = %q, want builtin", c.Source)
	}
	if c.Catalog.Len() != 2 {
		t.Fatalf("agents = %d, want 2", c.Catalog.Len())
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 {
		t.Fatalf("initial = %d, want 2", len(initial))
	}
	if initial[0].ID != "codex" || initial[0].Kind != "codex" {
		t.Fatalf("initial[0] = %+v", initial[0])
	}
	if initial[1].ID != "claude" || initial[1].Kind != "claude" {
		t.Fatalf("initial[1] = %+v", initial[1])
	}
	if len(initial) != 2 || initial[0].Args != nil || initial[1].Args != nil {
		t.Fatalf("default args must be empty, got %+v", initial)
	}
	if c.StartupTimeout != 30*time.Second || c.PromptTimeout != 30*time.Second {
		t.Fatalf("default timeouts = %s/%s, want 30s", c.StartupTimeout, c.PromptTimeout)
	}
}

func TestFourAgentFixturePreservesOrderAndInitial(t *testing.T) {
	p := writeTemp(t, fixture4)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != p {
		t.Fatalf("source = %q, want %q", c.Source, p)
	}
	wantOrder := []string{"codex", "claude", "codex-deepseek", "pi"}
	for i, id := range wantOrder {
		if c.Catalog.Definitions[i].ID != id {
			t.Fatalf("defs[%d].ID = %q, want %q", i, c.Catalog.Definitions[i].ID, id)
		}
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 {
		t.Fatalf("initial = %d, want 2", len(initial))
	}
	if initial[0].ID != "codex" || initial[1].ID != "claude" {
		t.Fatalf("initial = %s/%s, want codex/claude", initial[0].ID, initial[1].ID)
	}
	if c.StartupTimeout != 45*time.Second || c.PromptTimeout != 30*time.Second {
		t.Fatalf("timeouts = %s/%s", c.StartupTimeout, c.PromptTimeout)
	}
	ds, _ := c.Catalog.ByID("codex-deepseek")
	if ds.Kind != "codex" || len(ds.Args) != 2 || ds.Args[0] != "--profile" || ds.Args[1] != "deepseek" {
		t.Fatalf("codex-deepseek = %+v", ds)
	}
	pi, _ := c.Catalog.ByID("pi")
	if pi.Kind != "pi" || len(pi.Args) != 0 {
		t.Fatalf("pi = %+v", pi)
	}
}

func TestNoInitialAgentsUsesFirstTwo(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
[[agents]]
id = "c"
kind = "pi"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 {
		t.Fatalf("initial = %d, want 2", len(initial))
	}
	if initial[0].ID != "a" || initial[1].ID != "b" {
		t.Fatalf("initial = %s/%s, want a/b", initial[0].ID, initial[1].ID)
	}
}

func TestInitialAgentsOrderMapsToSlots(t *testing.T) {
	cfg := `version = 1
initial_agents = ["b", "a"]
[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 {
		t.Fatalf("initial = %d, want 2", len(initial))
	}
	if initial[0].ID != "a" || initial[1].ID != "b" {
		t.Fatalf("initial = %s/%s, want a/b (catalog order, not initial order)", initial[0].ID, initial[1].ID)
	}
}

func TestLabelDefaultsToID(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	codex, _ := c.Catalog.ByID("codex")
	if codex.Label != "codex" || codex.DisplayName() != "codex" {
		t.Fatalf("label fallback failed: %+v", codex)
	}
}

func TestExplicitMissingFileFails(t *testing.T) {
	_, err := Load("/definitely/not/here.toml")
	if err == nil {
		t.Fatal("expected error for missing explicit config")
	}
	if !strings.Contains(err.Error(), "not/here.toml") {
		t.Fatalf("error should mention path: %v", err)
	}
}

func TestInvalidTOMLFailsWithoutFallback(t *testing.T) {
	p := writeTemp(t, "version = 1\n[[agents]]\nid = [broken")
	if _, err := Load(p); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	cfg := `version = 1
unknown_option = true
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`
	p := writeTemp(t, cfg)
	_, err := Load(p)
	if err == nil {
		t.Fatal("expected unknown field error")
	}
	if !strings.Contains(err.Error(), "unknown") && !strings.Contains(err.Error(), "unknown_option") {
		t.Fatalf("error should mention unknown field: %v", err)
	}
}

func TestUnknownAgentFieldRejected(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "codex"
kind = "codex"
badfield = 1
[[agents]]
id = "claude"
kind = "claude"
`
	p := writeTemp(t, cfg)
	if _, err := Load(p); err == nil {
		t.Fatal("expected unknown agent field error")
	}
}

func TestValidationRejections(t *testing.T) {
	cases := []struct {
		name    string
		cfg     string
		wantErr string
	}{
		{"wrong version", `version = 2
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, "version"},
		{"zero agents", `version = 1`, "at least one"},
		{"duplicate id", `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "codex"
kind = "claude"
`, `duplicate id "codex"`},
		{"invalid id chars", `version = 1
[[agents]]
id = "bad id!"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, `id "bad id!"`},
		{"id starts with digit ok", `version = 1
[[agents]]
id = "1agent"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, ""},
		{"empty kind", `version = 1
[[agents]]
id = "codex"
kind = ""
[[agents]]
id = "claude"
kind = "claude"
`, "kind"},
		{"initial unknown id", `version = 1
initial_agents = ["codex", "nope"]
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, `initial_agents: "nope"`},
		{"initial duplicate", `version = 1
initial_agents = ["codex", "codex"]
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, "initial_agents"},

		{"startup timeout too long", `version = 1
startup_timeout = "600s"
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, "startup_timeout"},
		{"prompt timeout too short", `version = 1
prompt_timeout = "500ms"
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, "prompt_timeout"},
		{"bad duration", `version = 1
startup_timeout = "soon"
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
`, "startup_timeout"},
		{"args not strings", `version = 1
[[agents]]
id = "codex"
kind = "codex"
args = [1, 2]
[[agents]]
id = "claude"
kind = "claude"
`, "args"},
		{"too many agents", `version = 1
[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
[[agents]]
id = "c"
kind = "pi"
[[agents]]
id = "d"
kind = "pi"
[[agents]]
id = "e"
kind = "pi"
[[agents]]
id = "f"
kind = "pi"
[[agents]]
id = "g"
kind = "pi"
[[agents]]
id = "h"
kind = "pi"
[[agents]]
id = "i"
kind = "pi"
[[agents]]
id = "j"
kind = "pi"
[[agents]]
id = "k"
kind = "pi"
[[agents]]
id = "l"
kind = "pi"
[[agents]]
id = "m"
kind = "pi"
[[agents]]
id = "n"
kind = "pi"
[[agents]]
id = "o"
kind = "pi"
[[agents]]
id = "p"
kind = "pi"
[[agents]]
id = "q"
kind = "pi"
[[agents]]
id = "r"
kind = "pi"
[[agents]]
id = "s"
kind = "pi"
[[agents]]
id = "t"
kind = "pi"
[[agents]]
id = "u"
kind = "pi"
[[agents]]
id = "v"
kind = "pi"
[[agents]]
id = "w"
kind = "pi"
[[agents]]
id = "x"
kind = "pi"
[[agents]]
id = "y"
kind = "pi"
[[agents]]
id = "z"
kind = "pi"
[[agents]]
id = "aa"
kind = "pi"
[[agents]]
id = "bb"
kind = "pi"
[[agents]]
id = "cc"
kind = "pi"
[[agents]]
id = "dd"
kind = "pi"
[[agents]]
id = "ee"
kind = "pi"
[[agents]]
id = "ff"
kind = "pi"
[[agents]]
id = "gg"
kind = "pi"
[[agents]]
id = "hh"
kind = "pi"
[[agents]]
id = "ii"
kind = "pi"
[[agents]]
id = "jj"
kind = "pi"
[[agents]]
id = "kk"
kind = "pi"
[[agents]]
id = "ll"
kind = "pi"
[[agents]]
id = "mm"
kind = "pi"
[[agents]]
id = "nn"
kind = "pi"
[[agents]]
id = "oo"
kind = "pi"
[[agents]]
id = "pp"
kind = "pi"
[[agents]]
id = "qq"
kind = "pi"
[[agents]]
id = "rr"
kind = "pi"
[[agents]]
id = "ss"
kind = "pi"
[[agents]]
id = "tt"
kind = "pi"
[[agents]]
id = "uu"
kind = "pi"
[[agents]]
id = "vv"
kind = "pi"
[[agents]]
id = "ww"
kind = "pi"
[[agents]]
id = "xx"
kind = "pi"
[[agents]]
id = "yy"
kind = "pi"
[[agents]]
id = "zz"
kind = "pi"
[[agents]]
id = "a1"
kind = "pi"
[[agents]]
id = "b1"
kind = "pi"
[[agents]]
id = "c1"
kind = "pi"
[[agents]]
id = "d1"
kind = "pi"
[[agents]]
id = "e1"
kind = "pi"
[[agents]]
id = "f1"
kind = "pi"
[[agents]]
id = "g1"
kind = "pi"
[[agents]]
id = "h1"
kind = "pi"
[[agents]]
id = "i1"
kind = "pi"
[[agents]]
id = "j1"
kind = "pi"
[[agents]]
id = "k1"
kind = "pi"
[[agents]]
id = "l1"
kind = "pi"
[[agents]]
id = "m1"
kind = "pi"
[[agents]]
id = "n1"
kind = "pi"
[[agents]]
id = "o1"
kind = "pi"
[[agents]]
id = "p1"
kind = "pi"
[[agents]]
id = "q1"
kind = "pi"
[[agents]]
id = "r1"
kind = "pi"
[[agents]]
id = "s1"
kind = "pi"
[[agents]]
id = "t1"
kind = "pi"
[[agents]]
id = "u1"
kind = "pi"
[[agents]]
id = "v1"
kind = "pi"
[[agents]]
id = "w1"
kind = "pi"
[[agents]]
id = "x1"
kind = "pi"
[[agents]]
id = "y1"
kind = "pi"
[[agents]]
id = "z1"
kind = "pi"
[[agents]]
id = "a2"
kind = "pi"
[[agents]]
id = "b2"
kind = "pi"
[[agents]]
id = "c2"
kind = "pi"
[[agents]]
id = "d2"
kind = "pi"
`, "too many agents"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeTemp(t, tc.cfg)
			_, err := Load(p)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestArgsPreservedVerbatim(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "codex"
kind = "codex"
args = ["--profile", "deepseek", "$HOME/not expanded", "a b", "~", "&&"]
[[agents]]
id = "claude"
kind = "claude"
args = []
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	codex, _ := c.Catalog.ByID("codex")
	want := []string{"--profile", "deepseek", "$HOME/not expanded", "a b", "~", "&&"}
	if len(codex.Args) != len(want) {
		t.Fatalf("args = %v, want %v", codex.Args, want)
	}
	for i := range want {
		if codex.Args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, codex.Args[i], want[i])
		}
	}
}

func TestPerAgentTimeoutDefaultsToStartup(t *testing.T) {
	cfg := `version = 1
startup_timeout = "90s"
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "claude"
kind = "claude"
timeout = "5s"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	codex, _ := c.Catalog.ByID("codex")
	claude, _ := c.Catalog.ByID("claude")
	if codex.Timeout != 90*time.Second {
		t.Fatalf("codex timeout = %s, want 90s", codex.Timeout)
	}
	if claude.Timeout != 5*time.Second {
		t.Fatalf("claude timeout = %s, want 5s", claude.Timeout)
	}
}

func TestErrorMentionsConfigPathAndField(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "codex"
kind = "codex"
[[agents]]
id = "codex"
kind = "claude"
`
	p := writeTemp(t, cfg)
	_, err := Load(p)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), p) {
		t.Fatalf("error %q should mention path %q", err.Error(), p)
	}
	if !strings.Contains(err.Error(), "agents[1].id") {
		t.Fatalf("error %q should mention field agents[1].id", err.Error())
	}
}

func TestInitialDefinitionsReturnsDefinitions(t *testing.T) {
	p := writeTemp(t, fixture4)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 || initial[0].ID != "codex" || initial[1].ID != "claude" {
		t.Fatalf("unexpected initial pair: %+v", initial)
	}
	// Definitions are copies; mutating must not affect the catalog.
	initial[0].ID = "mutated"
	got, _ := c.Catalog.ByID("codex")
	if got.ID != "codex" {
		t.Fatal("InitialDefinitions must return copies")
	}
}

func TestCatalogAccessor(t *testing.T) {
	p := writeTemp(t, fixture4)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Catalog.Len() != 4 {
		t.Fatalf("Len = %d, want 4", c.Catalog.Len())
	}
	if c.Catalog.IndexOf("pi") != 3 {
		t.Fatalf("IndexOf(pi) = %d, want 3", c.Catalog.IndexOf("pi"))
	}
	var _ *domain.Catalog = c.Catalog
}

func TestSingleDefinitionLegal(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "codex"
kind = "codex"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Catalog.Len() != 1 {
		t.Fatalf("agents = %d, want 1", c.Catalog.Len())
	}
	initial := c.InitialDefinitions()
	if len(initial) != 1 || initial[0].ID != "codex" {
		t.Fatalf("initial = %+v, want [codex]", initial)
	}
}

func TestFourDefinitionsLegal(t *testing.T) {
	p := writeTemp(t, fixture4)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Catalog.Len() != 4 {
		t.Fatalf("agents = %d, want 4", c.Catalog.Len())
	}
}

func TestFiveDefinitionsLegal(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
[[agents]]
id = "c"
kind = "pi"
[[agents]]
id = "d"
kind = "pi"
[[agents]]
id = "e"
kind = "pi"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Catalog.Len() != 5 {
		t.Fatalf("definitions = %d, want 5", c.Catalog.Len())
	}
}

func definitionsConfig(n int) string {
	var b strings.Builder
	b.WriteString("version = 1\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "[[agents]]\nid = \"agent-%d\"\nkind = \"pi\"\n", i)
	}
	return b.String()
}

func TestDefinitionLimitIsIndependentFromFourActiveLimit(t *testing.T) {
	p := writeTemp(t, definitionsConfig(8))
	c, err := Load(p)
	if err != nil {
		t.Fatalf("8 definitions must be legal: %v", err)
	}
	if c.Catalog.Len() != 8 {
		t.Fatalf("definitions = %d, want 8", c.Catalog.Len())
	}

	p = writeTemp(t, definitionsConfig(9))
	_, err = Load(p)
	if err == nil || !strings.Contains(err.Error(), "too many agents") {
		t.Fatalf("9 definitions must be rejected, got %v", err)
	}
}

func TestInitialAgentsOneThreeFourLegal(t *testing.T) {
	agents := `[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
[[agents]]
id = "c"
kind = "pi"
[[agents]]
id = "d"
kind = "pi"
`
	cases := []struct {
		initial string
		want    []string
	}{
		{`initial_agents = ["c"]`, []string{"c"}},
		{`initial_agents = ["c", "a", "d"]`, []string{"a", "c", "d"}}, // catalog order, not initial order
		{`initial_agents = ["d", "c", "b", "a"]`, []string{"a", "b", "c", "d"}},
	}
	for _, tc := range cases {
		c, err := Load(writeTemp(t, "version = 1\n"+tc.initial+"\n"+agents))
		if err != nil {
			t.Fatalf("initial %q: %v", tc.initial, err)
		}
		initial := c.InitialDefinitions()
		if len(initial) != len(tc.want) {
			t.Fatalf("initial %q: got %d, want %d", tc.initial, len(initial), len(tc.want))
		}
		for i, id := range tc.want {
			if initial[i].ID != id {
				t.Fatalf("initial %q: [%d] = %q, want %q (catalog order)", tc.initial, i, initial[i].ID, id)
			}
		}
	}
}

func TestDefaultInitialWithSingleDefinition(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "pi"
kind = "pi"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	initial := c.InitialDefinitions()
	if len(initial) != 1 || initial[0].ID != "pi" {
		t.Fatalf("initial = %+v, want [pi]", initial)
	}
}

func TestDefaultInitialWithThreeDefinitionsStartsFirstTwo(t *testing.T) {
	cfg := `version = 1
[[agents]]
id = "a"
kind = "codex"
[[agents]]
id = "b"
kind = "claude"
[[agents]]
id = "c"
kind = "pi"
`
	p := writeTemp(t, cfg)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	initial := c.InitialDefinitions()
	if len(initial) != 2 || initial[0].ID != "a" || initial[1].ID != "b" {
		t.Fatalf("initial = %+v, want [a b]", initial)
	}
}

func TestTopRatioTargetsAboutSevenRowBottom(t *testing.T) {
	if BottomHeightTarget != 7 {
		t.Fatalf("BottomHeightTarget = %d, want 7", BottomHeightTarget)
	}
	// Normal terminals -- including 58/59-row tabs that previously tripped the
	// 0.85 clamp and rendered a 9-row bottom -- must land at ~7 rows.
	for _, h := range []int{28, 30, 40, 46, 58, 59, 60} {
		ratio := TopRatio(h)
		bottom := float64(h) * (1 - ratio)
		if bottom < 6.5 || bottom > 7.5 {
			t.Fatalf("h=%d: bottom = %.2f rows (ratio %.4f), want ~7", h, bottom, ratio)
		}
	}
	// Tiny terminals clamp to the min top ratio; huge ones to the max.
	if got := TopRatio(12); got != TopRatioMin {
		t.Fatalf("TopRatio(12) = %v, want clamp %v", got, TopRatioMin)
	}
	if got := TopRatio(120); got != TopRatioMax {
		t.Fatalf("TopRatio(120) = %v, want clamp %v", got, TopRatioMax)
	}
	if got := TopRatio(0); got != TopRatioMax {
		t.Fatalf("TopRatio(0) = %v, want default %v", got, TopRatioMax)
	}
}
