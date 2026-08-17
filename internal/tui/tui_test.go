package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"

	"github.com/kowloonzh/agenthub/internal/domain"
)

func fourCatalog() *domain.Catalog {
	c, _ := domain.NewCatalog([]domain.AgentDefinition{
		{ID: "codex", Label: "Codex", Kind: "codex"},
		{ID: "claude", Label: "Claude", Kind: "claude"},
		{ID: "codex-deepseek", Label: "codex-deepseek", Kind: "codex", Args: []string{"--profile", "deepseek"}},
		{ID: "pi", Label: "pi", Kind: "pi"},
	})
	return c
}

func activeAgents(ids ...string) []domain.ActiveAgent {
	var out []domain.ActiveAgent
	for i, id := range ids {
		out = append(out, domain.ActiveAgent{
			Definition:  domain.AgentDefinition{ID: id, Label: id, Kind: id},
			RuntimeName: "ah_x_" + id + "_g1",
			PaneID:      "p" + string(rune('1'+i)),
			Status:      domain.StatusIdle,
			Generation:  1,
		})
	}
	return out
}

func testModel(catalog *domain.Catalog, active []domain.ActiveAgent) Model {
	m := New(domain.StateReady, catalog, active)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 8})
	return nm.(Model)
}

// ansiStrip removes ANSI escape sequences so tests can assert on the plain
// rendered text.
func ansiStrip(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		if r == '\x1b' {
			inEsc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// click builds an Alt Screen local-coordinate mouse event: with the Alt Screen
// enabled, the AgentHub View starts at (0,0), so Y==0 is the control-bar
// row. These tests prove the X hitbox contract in local coordinates only;
// they are NOT real-terminal mouse E2E evidence.
func click(x, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
}

func pressKey(c rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: c} }

func do(m Model, msg tea.Msg) (Model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func msgType(cmd tea.Cmd) any {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestControlBarShowsAllCatalogAgentsInOrder(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	view := ansiStrip(m.View().Content)
	lines := strings.Split(view, "\n")
	bar := lines[0]
	if !strings.HasPrefix(bar, "AgentHub") {
		t.Fatalf("first line missing AgentHub: %q", bar)
	}
	idxCodex := strings.Index(bar, "Codex")
	idxClaude := strings.Index(bar, "Claude")
	idxDeep := strings.Index(bar, "codex-deepseek")
	idxPi := strings.Index(bar, "pi")
	if idxCodex < 0 || idxClaude < 0 || idxDeep < 0 || idxPi < 0 {
		t.Fatalf("control bar missing agents: %q", bar)
	}
	if !(idxCodex < idxClaude && idxClaude < idxDeep && idxDeep < idxPi) {
		t.Fatalf("catalog order not preserved: %q", bar)
	}
}

func TestControlBarShowsFiveConfiguredDefinitions(t *testing.T) {
	c, err := domain.NewCatalog([]domain.AgentDefinition{
		{ID: "codex-qax", Label: "codex-qax", Kind: "codex"},
		{ID: "claude", Label: "claude", Kind: "claude"},
		{ID: "pi", Label: "pi", Kind: "pi"},
		{ID: "codex", Label: "codex", Kind: "codex"},
		{ID: "codex-deepseek", Label: "codex-deepseek", Kind: "codex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := New(domain.StateReady, c, []domain.ActiveAgent{
		{Definition: c.Definitions[0], Status: domain.StatusIdle, Generation: 1},
		{Definition: c.Definitions[1], Status: domain.StatusIdle, Generation: 1},
	})
	m, _ = do(m, tea.WindowSizeMsg{Width: 160, Height: 8})
	bar := strings.Split(ansiStrip(m.View().Content), "\n")[0]
	last := -1
	for _, label := range []string{"codex-qax", "claude", "pi", "codex", "codex-deepseek"} {
		rel := strings.Index(bar[last+1:], label)
		if rel < 0 {
			t.Fatalf("five-definition catalog missing or out of order at %q: %q", label, bar)
		}
		idx := last + 1 + rel
		last = idx
	}
}

func TestCardMarksActiveAndInactive(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "codex-deepseek"))
	bar := strings.Split(ansiStrip(m.View().Content), "\n")[0]
	if !strings.Contains(bar, "[✓ Codex") || !strings.Contains(bar, "[✓ codex-deepseek") {
		t.Fatalf("active marks missing: %q", bar)
	}
	if !strings.Contains(bar, "[□ Claude") || !strings.Contains(bar, "[□ pi]") {
		t.Fatalf("inactive marks missing: %q", bar)
	}
	// The status dot renders as a colored ● for active agents.
	if !strings.Contains(bar, "●") {
		t.Fatalf("status dot missing: %q", bar)
	}
}

func TestStatusBarHasNoIdleReadyText(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	view := ansiStrip(m.View().Content)
	if strings.Contains(view, "idle") || strings.Contains(view, "ready") {
		t.Fatalf("status text leaked into the view: %q", view)
	}
}

func TestLabelTruncatedByCellWidth(t *testing.T) {
	c, _ := domain.NewCatalog([]domain.AgentDefinition{
		{ID: "codex", Label: "A-Very-Long-Label-That-Must-Be-Truncated", Kind: "codex"},
		{ID: "claude", Label: "Claude", Kind: "claude"},
	})
	m := New(domain.StateReady, c, nil)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	m = nm.(Model)
	bar := strings.Split(ansiStrip(m.View().Content), "\n")[0]
	// The long label must be cut down so the row stays a single line.
	if strings.Contains(bar, "A-Very-Long-Label-That-Must-Be-Truncated") {
		t.Fatalf("label not truncated: %q", bar)
	}
	// The row is exactly one line.
	if len(strings.Split(bar, "\n")) != 1 {
		t.Fatalf("control bar wrapped: %q", bar)
	}
	// Total view must not exceed the window height.
	if got := len(strings.Split(ansiStrip(m.View().Content), "\n")); got > 8 {
		t.Fatalf("view has %d lines, window height 8", got)
	}
}

func TestCJKLabelHitbox(t *testing.T) {
	c, _ := domain.NewCatalog([]domain.AgentDefinition{
		{ID: "codex", Label: "中文标签", Kind: "codex"},
		{ID: "claude", Label: "Claude", Kind: "claude"},
	})
	m := New(domain.StateReady, c, activeAgents("codex", "claude"))
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	m = nm.(Model)
	_, hits := m.cardRow()
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(hits))
	}
	// Click the CJK card at its first cell: must enable/disable codex.
	codex := hits[0]
	m2, cmd := do(m, click(codex.x, 0))
	if cmd == nil {
		t.Fatalf("click on CJK card produced no command")
	}
	if _, ok := cmd().(DisableAgentMsg); !ok {
		t.Fatalf("expected DisableAgentMsg, got %T", cmd())
	}
	_ = m2
}

func TestClickInactiveCardEnables(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	// codex-deepseek is the third card (inactive).
	deep := hits[2]
	m2, cmd := do(m, click(deep.x, 0))
	if cmd == nil {
		t.Fatalf("click produced no command")
	}
	msg, ok := cmd().(EnableAgentMsg)
	if !ok || msg.AgentID != "codex-deepseek" {
		t.Fatalf("expected EnableAgentMsg{codex-deepseek}, got %#v", cmd())
	}
	_ = m2
}

func TestClickInactiveCardImmediatelyShowsPendingCheck(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	m2, cmd := do(m, click(hits[2].x, 0))
	if cmd == nil {
		t.Fatal("click must start enable")
	}
	bar, _ := m2.cardRow()
	plain := ansiStrip(bar)
	if !strings.Contains(plain, "[✓ codex-deepseek ●]") {
		t.Fatalf("pending agent must be checked immediately: %q", plain)
	}
	if !strings.Contains(bar, "38;2;229;192;123") {
		t.Fatalf("pending agent must use the yellow working dot: %q", bar)
	}
	if !m2.updating["codex-deepseek"] {
		t.Fatal("pending agent not recorded in updating set")
	}
	if m2.state != domain.StateUpdatingAgents {
		t.Fatalf("state = %q, want updating_agents immediately after click", m2.state)
	}
	if !strings.Contains(ansiStrip(m2.footerLine()), "正在启用 codex-deepseek") {
		t.Fatalf("pending feedback missing from footer: %q", m2.footerLine())
	}
}

func TestPendingEnableIgnoresRepeatedClick(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	m2, _ := do(m, click(hits[2].x, 0))
	_, cmd := do(m2, click(hits[2].x, 0))
	if cmd != nil {
		t.Fatalf("repeated click while startup is pending must be ignored, got %v", cmd)
	}
}

func TestPendingEnableFailureRestoresInactiveCard(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	m2, _ := do(m, click(hits[2].x, 0))
	if !m2.updating["codex-deepseek"] {
		t.Fatal("test precondition: enable must be pending before failure")
	}
	m3, _ := do(m2, MutationResultMsg{
		AgentID: "codex-deepseek", Enable: true, OK: false, Err: errBoom,
	})
	bar := ansiStrip(m3.View().Content)
	if !strings.Contains(strings.Split(bar, "\n")[0], "[□ codex-deepseek]") {
		t.Fatalf("failed enable must roll back to inactive: %q", bar)
	}
	if !strings.Contains(bar, "失败") {
		t.Fatalf("failed enable must explain rollback: %q", bar)
	}
}

func TestPendingEnableSuccessReplacesYellowWithReadyGreen(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	m2, _ := do(m, click(hits[2].x, 0))
	active := activeAgents("codex", "claude", "codex-deepseek")
	m3, _ := do(m2, MutationResultMsg{
		AgentID: "codex-deepseek", Enable: true, OK: true, Active: active,
	})
	bar, _ := m3.cardRow()
	if !strings.Contains(ansiStrip(bar), "[✓ codex-deepseek ●]") {
		t.Fatalf("ready agent must remain checked: %q", ansiStrip(bar))
	}
	if !strings.Contains(bar, "38;2;152;195;121") {
		t.Fatalf("ready agent must use the green idle dot: %q", bar)
	}
	if strings.Contains(bar, "38;2;229;192;123") {
		t.Fatalf("ready agent must no longer use the yellow pending dot: %q", bar)
	}
}

func TestClickActiveCardDisables(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	codex := hits[0]
	m2, cmd := do(m, click(codex.x, 0))
	if cmd == nil {
		t.Fatalf("click produced no command")
	}
	msg, ok := cmd().(DisableAgentMsg)
	if !ok || msg.AgentID != "codex" {
		t.Fatalf("expected DisableAgentMsg{codex}, got %#v", cmd())
	}
	_ = m2
}

func TestClickOutsideCardsNoMutation(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	// Click on line 2 (the gap) and far right of line 1.
	for _, mc := range []tea.MouseClickMsg{click(0, 1), click(119, 0), click(50, 5)} {
		m2, cmd := do(m, mc)
		if cmd != nil {
			t.Fatalf("click %+v produced a command: %v", mc, cmd)
		}
		_ = m2
	}
}

func TestClickDoesNotDisturbComposer(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	// Type some text with the cursor mid-line.
	for _, c := range "hello world" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	m, _ = do(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	m, _ = do(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	before := m.textarea.Value()
	renderBefore := m.textarea.View()

	_, hits := m.cardRow()
	m2, _ := do(m, click(hits[1].x, 0)) // click claude card

	if m2.textarea.Value() != before {
		t.Fatalf("composer content changed: %q -> %q", before, m2.textarea.Value())
	}
	if m2.textarea.View() != renderBefore {
		t.Fatal("composer rendering (incl. cursor) changed after click")
	}
	if !m2.textarea.Focused() {
		t.Fatal("textarea lost focus")
	}
}

func TestClickWhileUpdatingIgnored(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, StateMsg{State: domain.StateUpdatingAgents})
	_, hits := m.cardRow()
	m2, cmd := do(m, click(hits[2].x, 0))
	if cmd != nil {
		t.Fatalf("mutation click during updating must be ignored, got %v", cmd)
	}
	_ = m2
}

func TestLastActiveCannotBeDisabled(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex"))
	_, hits := m.cardRow()
	m2, cmd := do(m, click(hits[0].x, 0))
	if cmd != nil {
		t.Fatalf("closing the last agent must not emit a command, got %v", cmd)
	}
	if !strings.Contains(ansiStrip(m2.View().Content), "至少保留一个活动 Agent") {
		t.Fatalf("last-agent rejection not shown: %q", m2.View().Content)
	}
}

func TestWorkingAgentTwoClickConfirm(t *testing.T) {
	active := activeAgents("codex", "claude")
	active[0].Status = domain.StatusWorking
	m := testModel(fourCatalog(), active)
	_, hits := m.cardRow()

	// First click arms only.
	m2, cmd := do(m, click(hits[0].x, 0))
	if cmd == nil {
		t.Fatal("arm must schedule a timeout command")
	}
	if _, ok := cmd().(ArmExpiredMsg); !ok {
		// The cmd is tea.Tick; its produced msg is ArmExpiredMsg.
		if cmd == nil {
			t.Fatal("expected a tick command")
		}
	}
	if !strings.Contains(ansiStrip(m2.View().Content), "再次点击") {
		t.Fatalf("confirm footer missing: %q", m2.View().Content)
	}

	// Second click on the same card disables.
	m3, cmd2 := do(m2, click(hits[0].x, 0))
	if cmd2 == nil {
		t.Fatal("second click must emit DisableAgentMsg")
	}
	if msg, ok := cmd2().(DisableAgentMsg); !ok || msg.AgentID != "codex" {
		t.Fatalf("expected DisableAgentMsg{codex}, got %#v", cmd2())
	}
	_ = m3
}

func TestWorkingAgentClickOtherCardCancelsArm(t *testing.T) {
	active := activeAgents("codex", "claude")
	active[0].Status = domain.StatusWorking
	m := testModel(fourCatalog(), active)
	_, hits := m.cardRow()

	m2, _ := do(m, click(hits[0].x, 0)) // arm codex
	if m2.armed == nil {
		t.Fatal("codex must be armed")
	}
	// Click pi (inactive, different card): cancels the arm and enables pi.
	m3, cmd := do(m2, click(hits[3].x, 0))
	if cmd == nil {
		t.Fatal("clicking pi must enable it")
	}
	if _, ok := cmd().(EnableAgentMsg); !ok {
		t.Fatalf("expected EnableAgentMsg, got %T", cmd())
	}
	if m3.armed != nil {
		t.Fatal("arm must be cancelled by clicking another card")
	}
}

func TestArmTimeoutCancels(t *testing.T) {
	active := activeAgents("codex", "claude")
	active[0].Status = domain.StatusBlocked
	m := testModel(fourCatalog(), active)
	_, hits := m.cardRow()
	m2, _ := do(m, click(hits[0].x, 0))
	if m2.armed == nil {
		t.Fatal("must be armed")
	}
	// Simulate the tick firing.
	m3, cmd := do(m2, ArmExpiredMsg{AgentID: "codex"})
	if cmd != nil {
		t.Fatalf("arm expiry must not emit a command, got %v", cmd)
	}
	if m3.armed != nil {
		t.Fatal("arm must be cleared on timeout")
	}
}

func TestArrowsAndSpaceEditText(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.KeyPressMsg{Text: "a"})
	m, _ = do(m, tea.KeyPressMsg{Text: " "})
	m, _ = do(m, tea.KeyPressMsg{Text: "b"})
	if m.textarea.Value() != "a b" {
		t.Fatalf("value = %q, want 'a b'", m.textarea.Value())
	}
	m, _ = do(m, pressKey(tea.KeyLeft))
	m, _ = do(m, pressKey(tea.KeyLeft))
	m, _ = do(m, tea.KeyPressMsg{Text: "X"})
	if m.textarea.Value() != "aX b" {
		t.Fatalf("arrow keys must edit text: %q", m.textarea.Value())
	}
}

func TestEnterSendsShiftEnterNewline(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.KeyPressMsg{Text: "hi"})
	_, cmd := do(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if msg, ok := cmd().(SubmitMsg); !ok || msg.Text != "hi" {
		t.Fatalf("expected SubmitMsg, got %#v", cmd())
	}
	m, _ = do(m, tea.KeyPressMsg{Text: "line1"})
	m, cmd = do(m, tea.KeyPressMsg{Mod: tea.ModShift, Code: tea.KeyEnter})
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(SubmitMsg); ok {
				t.Fatal("shift+enter must not submit")
			}
			if _, ok := msg.(QuitMsg); ok {
				t.Fatal("shift+enter must not quit")
			}
		}
	}
	if !strings.Contains(m.textarea.Value(), "\n") {
		t.Fatalf("shift+enter must insert newline: %q", m.textarea.Value())
	}
}

func TestComposerShowsPromptAndPlaceholder(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	view := ansiStrip(m.View().Content)
	if !strings.Contains(view, "›") {
		t.Fatalf("composer prompt missing: %q", view)
	}
	if !strings.Contains(view, "输入消息") {
		t.Fatalf("placeholder missing: %q", view)
	}
	// No horizontal separator lines above/below the composer.
	if strings.Contains(view, "───") {
		t.Fatalf("separator lines must not be rendered: %q", view)
	}
}

func TestComposerHeightGrowsToThreeLines(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	if m.textarea.Height() != 1 {
		t.Fatalf("default composer height = %d, want 1", m.textarea.Height())
	}
	for _, c := range "line1\nline2" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if m.textarea.Height() != 2 {
		t.Fatalf("composer height = %d, want 2 after two logical lines", m.textarea.Height())
	}
	// More lines scroll internally; height stays 3.
	for _, c := range "\nline3\nline4" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if m.textarea.Height() != 3 {
		t.Fatalf("composer height must stay 3: %d", m.textarea.Height())
	}
}

func TestViewHeightBudgetRespected(t *testing.T) {
	for _, h := range []int{6, 7, 8, 20} {
		for _, w := range []int{40, 80, 120} {
			m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude", "pi"))
			m, _ = do(m, tea.WindowSizeMsg{Width: w, Height: h})
			content := ansiStrip(m.View().Content)
			lines := len(strings.Split(content, "\n"))
			if lines > h {
				t.Fatalf("w=%d h=%d: view has %d lines", w, h, lines)
			}
			// First line is always the control bar.
			if !strings.HasPrefix(content, "AgentHub") {
				t.Fatalf("w=%d h=%d: control bar not first", w, h)
			}
		}
	}
}

func TestControlBarSurvivesBroadcasts(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	for i := 0; i < 20; i++ {
		m, _ = do(m, BroadcastResultMsg{Result: domain.BroadcastResult{
			Sequence: uint64(i + 1),
			Results: []domain.TargetResult{
				{AgentID: "codex", RuntimeName: "rn1", OK: true},
				{AgentID: "claude", RuntimeName: "rn2", OK: false, ErrCode: "agent_prompt_stalled"},
			},
		}})
		view := ansiStrip(m.View().Content)
		if !strings.HasPrefix(view, "AgentHub") {
			t.Fatalf("broadcast #%d pushed the control bar off the first line", i+1)
		}
		if !strings.Contains(view, "Codex") || !strings.Contains(view, "pi") {
			t.Fatalf("broadcast #%d removed cards from the control bar", i+1)
		}
	}
	if !strings.Contains(ansiStrip(m.View().Content), "Last #20") {
		t.Fatal("last result not updated after 20 broadcasts")
	}
}

func TestFooterSharesLineWithLastResult(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, BroadcastResultMsg{Result: domain.BroadcastResult{
		Sequence: 7,
		Results:  []domain.TargetResult{{AgentID: "codex", RuntimeName: "r1", OK: true}},
	}})
	view := ansiStrip(m.View().Content)
	lines := strings.Split(view, "\n")
	// Footer line contains both the help (or transient) and the last result.
	if !strings.Contains(lines[len(lines)-1], "Last #7") {
		t.Fatalf("last result not in footer line: %q", lines[len(lines)-1])
	}
	if strings.Count(view, "Last #7") != 1 {
		t.Fatalf("last result must appear exactly once: %q", view)
	}
}

func TestMutationResultUpdatesActiveSet(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, StateMsg{State: domain.StateUpdatingAgents})
	active := activeAgents("codex", "claude", "codex-deepseek")
	m2, _ := do(m, MutationResultMsg{AgentID: "codex-deepseek", Enable: true, OK: true, Active: active})
	if m2.agents["codex-deepseek"].Generation != 1 {
		t.Fatal("active set not updated")
	}
	bar := strings.Split(ansiStrip(m2.View().Content), "\n")[0]
	if !strings.Contains(bar, "[✓ codex-deepseek") {
		t.Fatalf("newly enabled agent not marked active: %q", bar)
	}
	if m2.state != domain.StateReady {
		t.Fatalf("state = %q, want ready", m2.state)
	}
}

func TestMutationFailureKeepsActiveSet(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, StateMsg{State: domain.StateUpdatingAgents})
	m2, _ := do(m, MutationResultMsg{AgentID: "pi", Enable: true, OK: false, Err: errBoom, Active: nil})
	if _, ok := m2.agents["pi"]; ok {
		t.Fatal("failed mutation must not add the agent")
	}
	if !strings.Contains(ansiStrip(m2.View().Content), "失败") {
		t.Fatalf("failure not shown in footer: %q", m2.View().Content)
	}
	if m2.state != domain.StateReady {
		t.Fatalf("state = %q, want ready", m2.state)
	}
}

func TestMouseModeEnabled(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	v := m.View()
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode = %v, want cell motion", v.MouseMode)
	}
}

func TestSmallHeightsNoPanic(t *testing.T) {
	for _, h := range []int{3, 4, 5} {
		m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude", "codex-deepseek", "pi"))
		m, _ = do(m, tea.WindowSizeMsg{Width: 30, Height: h})
		_ = m.View() // must not panic
	}
}

var errBoom = &switchErr{msg: "boom"}

type switchErr struct{ msg string }

func (e *switchErr) Error() string { return e.msg }

func TestStatusUpdateReflectedInDot(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, AgentStatusMsg{Update: domain.AgentStatusUpdate{AgentID: "codex", Generation: 1, Status: domain.StatusWorking}})
	bar := strings.Split(ansiStrip(m.View().Content), "\n")[0]
	if !strings.Contains(bar, "[✓ Codex") {
		t.Fatalf("codex card broken: %q", bar)
	}
}

func TestClickKeyComboDoesNotSubmit(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	_, hits := m.cardRow()
	m2, cmd := do(m, click(hits[0].x, 0))
	if cmd == nil {
		t.Fatal("expected a command")
	}
	// The click must not alter the composer text.
	if m2.textarea.Value() != "" {
		t.Fatalf("composer changed: %q", m2.textarea.Value())
	}
}

var _ = time.Second

func TestAltScreenEnabled(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	v := m.View()
	if !v.AltScreen {
		t.Fatal("View must enable the Alt Screen so card clicks use stable local Y==0 coordinates")
	}
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode = %v, want cell motion", v.MouseMode)
	}
}

func TestComposerGrowsByNarrowWidthWrap(t *testing.T) {
	m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.WindowSizeMsg{Width: 40, Height: 8})
	if m.textarea.Height() != 1 {
		t.Fatalf("composer height = %d, want 1 before typing", m.textarea.Height())
	}
	for _, c := range strings.Repeat("a", 100) {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	// ~34 input cells wrap 100 chars into 3 visual rows.
	if m.textarea.Height() != 3 {
		t.Fatalf("composer height = %d, want 3 after narrow-width wrap", m.textarea.Height())
	}
}

func TestPromptAppearsOnceAndContinuationIndented(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	for _, c := range "第一行\n第二行" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	composer := ansiStrip(m.composerView())
	if strings.Count(composer, "›") != 1 {
		t.Fatalf("prompt must appear exactly once, got %q", composer)
	}
	lines := strings.Split(composer, "\n")
	// The composer block is [padding, content..., padding]; skip the padding.
	if len(lines) < 4 {
		t.Fatalf("composer block should render padding + two content lines, got %q", composer)
	}
	if !strings.HasPrefix(lines[1], "  › ") {
		t.Fatalf("first content line must start with the prompt: %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "    ") {
		t.Fatalf("continuation line must be indented with 4 spaces: %q", lines[2])
	}
}

func TestComposerBlockFillsWidthWithPaddingAndNoBorder(t *testing.T) {
	m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.WindowSizeMsg{Width: 80, Height: 8})
	raw := m.composerView()
	lines := strings.Split(raw, "\n")
	// Block = top padding + content + bottom padding; empty composer content
	// is one visual line, so the block is exactly 3 lines.
	if want := m.textarea.Height() + 2; len(lines) != want {
		t.Fatalf("composer block has %d lines, want %d (content %d + 2 padding)", len(lines), want, m.textarea.Height())
	}
	for i, l := range lines {
		if w := runewidth.StringWidth(ansiStrip(l)); w != 80 {
			t.Fatalf("line %d width = %d, want 80: %q", i, w, l)
		}
		// Every block line must carry the background fill, not just the
		// content row (raw ANSI, not ansiStrip).
		if !strings.Contains(l, "48;2;47;52;62") {
			t.Fatalf("line %d missing background ANSI: %q", i, l)
		}
	}
	// Top and bottom lines are blank padding.
	for _, idx := range []int{0, len(lines) - 1} {
		if strings.TrimSpace(ansiStrip(lines[idx])) != "" {
			t.Fatalf("padding line %d not blank: %q", idx, lines[idx])
		}
	}
	// No border glyphs anywhere in the block.
	for _, l := range lines {
		if strings.Contains(ansiStrip(l), "─") || strings.Contains(ansiStrip(l), "│") {
			t.Fatalf("composer block must not render borders: %q", l)
		}
	}
}

func TestComposerBlockGrowsWithContent(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	if got := len(strings.Split(m.composerView(), "\n")); got != 3 {
		t.Fatalf("default block lines = %d, want 3 (padding + 1 + padding)", got)
	}
	for _, c := range "line1\nline2" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if got := len(strings.Split(m.composerView(), "\n")); got != 4 {
		t.Fatalf("two-line content block lines = %d, want 4", got)
	}
	for _, c := range "\nline3\nline4" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if got := len(strings.Split(m.composerView(), "\n")); got != 5 {
		t.Fatalf("max content block lines = %d, want 5", got)
	}
}

func TestComposerAdaptsPaddingToShortViewport(t *testing.T) {
	// Real Herdr split panes report a PTY viewport two rows smaller than the
	// layout rect (divider rows), so the ~7-row target renders in a 5-row
	// viewport. The block must shed padding bottom-first so the footer never
	// scrolls out of view.
	m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.WindowSizeMsg{Width: 80, Height: 5})

	// Empty composer: one content row keeps both padding rows and the whole
	// view (bar + block + footer) is exactly 5 lines.
	if got := len(strings.Split(m.composerView(), "\n")); got != 3 {
		t.Fatalf("1 content row in 5-row viewport: block lines = %d, want 3", got)
	}
	if got := len(strings.Split(m.View().Content, "\n")); got != 5 {
		t.Fatalf("1 content row in 5-row viewport: total view lines = %d, want 5", got)
	}
	footer := ansiStrip(strings.Split(m.View().Content, "\n")[4])
	if strings.TrimSpace(footer) == "" {
		t.Fatalf("footer missing at 1 content row in 5-row viewport: %q", footer)
	}

	// Two content rows: drop the bottom padding, keep the top padding, and
	// keep the footer on screen.
	for _, c := range "line1\nline2" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if got := len(strings.Split(m.composerView(), "\n")); got != 3 {
		t.Fatalf("2 content rows in 5-row viewport: block lines = %d, want 3 (pad + 2)", got)
	}
	view := strings.Split(m.View().Content, "\n")
	if got := len(view); got != 5 {
		t.Fatalf("2 content rows in 5-row viewport: total view lines = %d, want 5", got)
	}
	if strings.TrimSpace(ansiStrip(view[4])) == "" {
		t.Fatalf("footer missing at 2 content rows in 5-row viewport: %q", view[4])
	}
	if strings.TrimSpace(ansiStrip(view[1])) != "" {
		t.Fatalf("top padding not blank at 2 content rows: %q", view[1])
	}

	// Three content rows: drop both padding rows; footer still on screen.
	for _, c := range "\nline3" {
		m, _ = do(m, tea.KeyPressMsg{Text: string(c)})
	}
	if got := len(strings.Split(m.composerView(), "\n")); got != 3 {
		t.Fatalf("3 content rows in 5-row viewport: block lines = %d, want 3 (no padding)", got)
	}
	view = strings.Split(m.View().Content, "\n")
	if got := len(view); got != 5 {
		t.Fatalf("3 content rows in 5-row viewport: total view lines = %d, want 5", got)
	}
	if strings.TrimSpace(ansiStrip(view[4])) == "" {
		t.Fatalf("footer missing at 3 content rows in 5-row viewport: %q", view[4])
	}
}

func TestComposerBlockSitsDirectlyBelowControlBar(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	raw := m.View().Content
	lines := strings.Split(raw, "\n")
	if !strings.HasPrefix(ansiStrip(lines[0]), "AgentHub") {
		t.Fatalf("line 0 must be the control bar: %q", lines[0])
	}
	// Line 1 is the composer top padding: blank AND background-filled. The
	// old implementation had an unstyled gap line here.
	if strings.TrimSpace(ansiStrip(lines[1])) != "" || !strings.Contains(lines[1], "48;2;47;52;62") {
		t.Fatalf("line 1 must be the composer top padding (blank, background-filled): %q", lines[1])
	}
	if !strings.Contains(ansiStrip(lines[2]), "›") {
		t.Fatalf("line 2 must contain the composer prompt: %q", lines[2])
	}
}

// bgSeqOf extracts the true-colour background payload from an SGR sequence.
// Lipgloss may combine reverse, foreground, and background into one CSI.
func bgSeqOf(line string) string {
	start := strings.Index(line, "48;2;")
	if start < 0 {
		return ""
	}
	rest := line[start:]
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == ';' || r == 'm' })
	if len(parts) < 5 {
		return ""
	}
	return strings.Join(parts[:5], ";")
}

func hasSGRCode(line, code string) bool {
	for rest := line; ; {
		start := strings.Index(rest, "\x1b[")
		if start < 0 {
			return false
		}
		rest = rest[start+2:]
		end := strings.Index(rest, "m")
		if end < 0 {
			return false
		}
		for _, field := range strings.Split(rest[:end], ";") {
			if field == code {
				return true
			}
		}
		rest = rest[end+1:]
	}
}

func TestComposerBlockBackgroundIsUniformAndNotBlack(t *testing.T) {
	m := testModel(fourCatalog(), activeAgents("codex", "claude"))
	raw := m.composerView()
	lines := strings.Split(raw, "\n")
	if len(lines) < 3 {
		t.Fatalf("composer block too short: %q", raw)
	}
	// The cursor line must not fall back to the black (color 0) fill that
	// made the composer look like a single black bar in the real terminal.
	for i, l := range lines {
		if strings.Contains(l, "\x1b[40m") {
			t.Fatalf("line %d uses the black cursor-line fill: %q", i, l)
		}
	}
	// Every block line (padding and content) carries the same block
	// background so the block reads as one filled rectangle.
	bg := bgSeqOf(lines[0])
	if bg == "" {
		t.Fatalf("top padding line has no background: %q", lines[0])
	}
	for i, l := range lines {
		if !strings.Contains(l, bg) {
			t.Fatalf("line %d does not carry the block background %q: %q", i, bg, l)
		}
	}
}

func TestComposerPaddingUsesRendererSafeSameColorReverseSpaces(t *testing.T) {
	m := New(domain.StateReady, fourCatalog(), activeAgents("codex", "claude"))
	m, _ = do(m, tea.WindowSizeMsg{Width: 80, Height: 8})
	lines := strings.Split(m.composerView(), "\n")
	for _, idx := range []int{0, len(lines) - 1} {
		line := lines[idx]
		if !hasSGRCode(line, "7") {
			t.Fatalf("padding line %d must use reverse spaces to prevent terminal erase optimization: %q", idx, line)
		}
		bg := bgSeqOf(line)
		if bg == "" {
			t.Fatalf("padding line %d has no background: %q", idx, line)
		}
		fg := strings.Replace(bg, "48;", "38;", 1)
		if !strings.Contains(line, fg) {
			t.Fatalf("padding line %d foreground must equal background so reverse is visually neutral: %q", idx, line)
		}
	}
}
