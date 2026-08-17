package layout

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"testing"

	"github.com/kowloonzh/agenthub/internal/config"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

// bspSim mirrors Herdr's pane.split / pane.swap / pane.close /
// layout.set_split_ratio semantics on an in-memory BSP tree with rects, so
// the layout manager can be tested against an authoritative reading order.
type bspSim struct {
	root     *simNode
	nextID   int
	ratioOps []herdr.SetSplitRatioRequest
}

type simNode struct {
	pane  string    // leaf
	split *simSplit // internal
	rect  [4]int    // x, y, w, h
}

type simSplit struct {
	direction herdr.SplitDirection
	ratio     float64
	first     *simNode
	second    *simNode
}

func newSim(w, h int) *bspSim {
	s := &bspSim{nextID: 1}
	s.root = &simNode{pane: "source", rect: [4]int{0, 0, w, h}}
	return s
}

func (s *bspSim) find(id string) *simNode {
	var f func(n *simNode) *simNode
	f = func(n *simNode) *simNode {
		if n == nil {
			return nil
		}
		if n.pane == id {
			return n
		}
		if n.split != nil {
			if x := f(n.split.first); x != nil {
				return x
			}
			return f(n.split.second)
		}
		return nil
	}
	return f(s.root)
}

func (s *bspSim) nextPane() string {
	s.nextID++
	return fmt.Sprintf("p%d", s.nextID)
}

func (s *bspSim) split(target string, dir herdr.SplitDirection, ratio float64) string {
	n := s.find(target)
	if n == nil {
		panic("split: pane not found " + target)
	}
	newID := s.nextPane()
	x, y, w, h := n.rect[0], n.rect[1], n.rect[2], n.rect[3]
	var r1, r2 [4]int
	if dir == herdr.SplitRight {
		leftW := int(float64(w) * ratio)
		r1 = [4]int{x, y, leftW, h}
		r2 = [4]int{x + leftW, y, w - leftW, h}
	} else {
		topH := int(float64(h) * ratio)
		r1 = [4]int{x, y, w, topH}
		r2 = [4]int{x, y + topH, w, h - topH}
	}
	n.pane = ""
	n.split = &simSplit{direction: dir, ratio: ratio}
	n.split.first = &simNode{pane: target, rect: r1}
	n.split.second = &simNode{pane: newID, rect: r2}
	return newID
}

func (s *bspSim) swap(a, b string) {
	na, nb := s.find(a), s.find(b)
	if na == nil || nb == nil {
		panic("swap: pane not found")
	}
	na.rect, nb.rect = nb.rect, na.rect
	// Keep pane ids on their nodes; only rects (positions) are exchanged.
}

func (s *bspSim) close(id string) {
	var remove func(n *simNode) bool
	remove = func(n *simNode) bool {
		if n.split == nil {
			return false
		}
		for _, child := range []*simNode{n.split.first, n.split.second} {
			if child.pane == id {
				// Replace the other child in place of this split.
				other := n.split.second
				if child == n.split.second {
					other = n.split.first
				}
				n.pane = other.pane
				n.split = other.split
				n.rect = other.rect
				return true
			}
			if child.split != nil && remove(child) {
				return true
			}
		}
		return false
	}
	if !remove(s.root) {
		panic("close: pane not found " + id)
	}
}

func (s *bspSim) setRatio(path []bool, ratio float64) {
	s.ratioOps = append(s.ratioOps, herdr.SetSplitRatioRequest{Path: append([]bool(nil), path...), Ratio: ratio})
	var n = s.root
	for _, goRight := range path {
		if n.split == nil {
			return
		}
		if goRight {
			n = n.split.second
		} else {
			n = n.split.first
		}
	}
	if n.split == nil {
		return
	}
	n.split.ratio = ratio
	// Recompute the subtree rects.
	var rec func(node *simNode, x, y, w, h int)
	rec = func(node *simNode, x, y, w, h int) {
		node.rect = [4]int{x, y, w, h}
		if node.split == nil {
			return
		}
		if node.split.direction == herdr.SplitRight {
			leftW := int(float64(w) * node.split.ratio)
			rec(node.split.first, x, y, leftW, h)
			rec(node.split.second, x+leftW, y, w-leftW, h)
		} else {
			topH := int(float64(h) * node.split.ratio)
			rec(node.split.first, x, y, w, topH)
			rec(node.split.second, x, y+topH, w, h-topH)
		}
	}
	rec(n, n.rect[0], n.rect[1], n.rect[2], n.rect[3])
}

// readingOrder returns leaf pane ids sorted by (y, x), excluding the source
// pane if present.
func (s *bspSim) readingOrder() []string {
	var leaves []*simNode
	var walk func(n *simNode)
	walk = func(n *simNode) {
		if n.split == nil {
			leaves = append(leaves, n)
			return
		}
		walk(n.split.first)
		walk(n.split.second)
	}
	walk(s.root)
	sort.SliceStable(leaves, func(i, j int) bool {
		if leaves[i].rect[1] != leaves[j].rect[1] {
			return leaves[i].rect[1] < leaves[j].rect[1]
		}
		return leaves[i].rect[0] < leaves[j].rect[0]
	})
	var out []string
	for _, l := range leaves {
		if l.pane != "source" {
			out = append(out, l.pane)
		}
	}
	return out
}

func (s *bspSim) layout() *herdr.Layout {
	var panes []herdr.LayoutPane
	var walk func(n *simNode)
	walk = func(n *simNode) {
		if n.split == nil {
			panes = append(panes, herdr.LayoutPane{PaneID: n.pane, Rect: herdr.Rect{X: n.rect[0], Y: n.rect[1], Width: n.rect[2], Height: n.rect[3]}})
			return
		}
		walk(n.split.first)
		walk(n.split.second)
	}
	walk(s.root)
	return &herdr.Layout{Panes: panes}
}

// simClient wires the bspSim into a herdrmock.Client.
func simClient(sim *bspSim) *herdrmock.Client {
	c := &herdrmock.Client{}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		id := sim.split(req.TargetPaneID, req.Direction, *req.Ratio)
		return &herdr.PaneInfo{PaneID: id}, nil
	}
	c.SwapFn = func(ctx context.Context, a, b string) (*herdr.SwapResult, error) {
		sim.swap(a, b)
		return &herdr.SwapResult{Changed: true}, nil
	}
	c.CloseFn = func(ctx context.Context, paneID string) error {
		sim.close(paneID)
		return nil
	}
	c.RatioFn = func(ctx context.Context, req herdr.SetSplitRatioRequest) error {
		sim.setRatio(req.Path, req.Ratio)
		return nil
	}
	c.LayoutFn = func(ctx context.Context, paneID string) (*herdr.Layout, error) {
		return sim.layout(), nil
	}
	return c
}

// setup simulates the app startup: split source down, swap so the source is
// at the bottom, then the given number of agent panes.
func setupSim(t *testing.T, count int) (*bspSim, *herdrmock.Client, *Manager, []string) {
	t.Helper()
	sim := newSim(240, 60)
	// Startup: split source down, swap. The manager's Create does this.
	c := simClient(sim)
	m := New(c, "source", "/cwd", 60)
	panes, err := m.Create(context.Background(), count)
	if err != nil {
		t.Fatal(err)
	}
	return sim, c, m, panes
}

func TestCreateOnePane(t *testing.T) {
	sim, c, _, panes := setupSim(t, 1)
	if !reflect.DeepEqual(panes, []string{"p2"}) {
		t.Fatalf("panes = %v, want [p2]", panes)
	}
	if got := sim.readingOrder(); !reflect.DeepEqual(got, []string{"p2"}) {
		t.Fatalf("reading order = %v", got)
	}
	want := []string{"split:down", "swap"}
	if !reflect.DeepEqual(c.Calls(), want) {
		t.Fatalf("calls = %v, want %v", c.Calls(), want)
	}
}

func TestCreateTwoThreeFour(t *testing.T) {
	for count, wantOrder := range map[int][]string{
		2: {"p2", "p3"},
		3: {"p2", "p3", "p4"},
		4: {"p2", "p3", "p4", "p5"},
	} {
		sim, _, _, panes := setupSim(t, count)
		if !reflect.DeepEqual(panes, wantOrder) {
			t.Fatalf("N=%d panes = %v, want %v", count, panes, wantOrder)
		}
		if got := sim.readingOrder(); !reflect.DeepEqual(got, wantOrder) {
			t.Fatalf("N=%d reading order = %v, want %v", count, got, wantOrder)
		}
	}
}

func TestCreateThreeSetsAreaRatio(t *testing.T) {
	sim, _, _, _ := setupSim(t, 3)
	if len(sim.ratioOps) != 1 || sim.ratioOps[0].Ratio != 2.0/3.0 {
		t.Fatalf("ratio ops = %+v, want one 2/3", sim.ratioOps)
	}
}

func TestCreateFourSetsAreaRatio(t *testing.T) {
	sim, _, _, _ := setupSim(t, 4)
	if len(sim.ratioOps) != 2 || sim.ratioOps[1].Ratio != 0.5 {
		t.Fatalf("ratio ops = %+v, want final 0.5", sim.ratioOps)
	}
}

func TestAddAgentGrowsLayout(t *testing.T) {
	sim, c, m, panes := setupSim(t, 2)
	c.Calls() // ignore setup calls
	newPane, err := m.AddAgent(context.Background(), panes)
	if err != nil {
		t.Fatal(err)
	}
	panes = append(panes, newPane)
	if !reflect.DeepEqual(sim.readingOrder(), panes) {
		t.Fatalf("reading order = %v, want %v", sim.readingOrder(), panes)
	}
	// 2->3 requires a down split of the first pane and a 2/3 area ratio.
	if len(sim.ratioOps) != 1 || sim.ratioOps[0].Ratio != 2.0/3.0 {
		t.Fatalf("ratio ops = %+v", sim.ratioOps)
	}

	newPane2, err := m.AddAgent(context.Background(), panes)
	if err != nil {
		t.Fatal(err)
	}
	panes = append(panes, newPane2)
	if !reflect.DeepEqual(sim.readingOrder(), panes) {
		t.Fatalf("reading order = %v, want %v", sim.readingOrder(), panes)
	}
	if got := len(sim.ratioOps); got != 2 || sim.ratioOps[1].Ratio != 0.5 {
		t.Fatalf("ratio ops = %+v", sim.ratioOps)
	}
	_ = c
}

func TestAddBeyondFourRejected(t *testing.T) {
	_, _, m, panes := setupSim(t, 4)
	if _, err := m.AddAgent(context.Background(), panes); err == nil {
		t.Fatal("fifth add must fail")
	}
}

func TestRemoveLeafAgent(t *testing.T) {
	// 4->3 removing D (the leaf, last in catalog order).
	sim, c, m, panes := setupSim(t, 4)
	_ = c
	target := panes[3]
	if err := m.RemoveAgent(context.Background(), panes, target); err != nil {
		t.Fatal(err)
	}
	want := panes[:3]
	if got := sim.readingOrder(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reading order = %v, want %v", got, want)
	}
	// After the close the area ratio returns to 2/3.
	if len(sim.ratioOps) < 3 || sim.ratioOps[len(sim.ratioOps)-1].Ratio != 2.0/3.0 {
		t.Fatalf("ratio ops = %+v", sim.ratioOps)
	}
}

func TestRemoveArbitraryAgentCanonicalizes(t *testing.T) {
	// 4->3 removing A (first in catalog order) requires a swap to the leaf
	// and canonicalizing swaps afterwards.
	sim, _, m, panes := setupSim(t, 4)
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err != nil {
		t.Fatal(err)
	}
	remaining := []string{panes[1], panes[2], panes[3]}
	if got := sim.readingOrder(); !reflect.DeepEqual(got, remaining) {
		t.Fatalf("reading order = %v, want catalog order %v", got, remaining)
	}
}

func TestRemoveMiddleAgentCanonicalizes(t *testing.T) {
	sim, _, m, panes := setupSim(t, 4)
	if err := m.RemoveAgent(context.Background(), panes, panes[1]); err != nil {
		t.Fatal(err)
	}
	remaining := []string{panes[0], panes[2], panes[3]}
	if got := sim.readingOrder(); !reflect.DeepEqual(got, remaining) {
		t.Fatalf("reading order = %v, want %v", got, remaining)
	}
}

func TestRemoveDownToOne(t *testing.T) {
	sim, _, m, panes := setupSim(t, 3)
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err != nil {
		t.Fatal(err)
	}
	// Remaining: panes[1], panes[2] in catalog order.
	if got := sim.readingOrder(); !reflect.DeepEqual(got, []string{panes[1], panes[2]}) {
		t.Fatalf("reading order = %v", got)
	}
	if err := m.RemoveAgent(context.Background(), []string{panes[1], panes[2]}, panes[2]); err != nil {
		t.Fatal(err)
	}
	if got := sim.readingOrder(); !reflect.DeepEqual(got, []string{panes[1]}) {
		t.Fatalf("reading order = %v", got)
	}
}

func TestRemoveLastRejected(t *testing.T) {
	_, _, m, panes := setupSim(t, 1)
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err == nil {
		t.Fatal("removing the last agent pane must fail")
	}
}

func TestRemoveSwapFailureKeepsTarget(t *testing.T) {
	sim, c, m, panes := setupSim(t, 4)
	c.SwapFn = func(ctx context.Context, a, b string) (*herdr.SwapResult, error) {
		if a == panes[0] {
			return nil, errors.New("swap boom")
		}
		sim.swap(a, b)
		return &herdr.SwapResult{Changed: true}, nil
	}
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err == nil {
		t.Fatal("expected swap failure")
	}
	// Target pane still in the layout and still owned.
	if got := sim.readingOrder(); !reflect.DeepEqual(got, panes) {
		t.Fatalf("layout changed on swap failure: %v", got)
	}
	own := m.Ownership()
	for _, p := range panes {
		if !own.Owns(p) {
			t.Fatalf("pane %s lost from ownership", p)
		}
	}
}

func TestRemoveCloseFailureKeepsTarget(t *testing.T) {
	sim, c, m, panes := setupSim(t, 4)
	c.CloseFn = func(ctx context.Context, paneID string) error {
		if paneID == panes[0] {
			return errors.New("close boom")
		}
		sim.close(paneID)
		return nil
	}
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err == nil {
		t.Fatal("expected close failure")
	}
	own := m.Ownership()
	if !own.Owns(panes[0]) {
		t.Fatal("target must stay owned when close failed")
	}
	// The layout still contains all four panes.
	if got := sim.readingOrder(); len(got) != 4 {
		t.Fatalf("panes closed on failure: %v", got)
	}
}

func TestAddSplitFailureNoOwnershipChange(t *testing.T) {
	sim, c, m, panes := setupSim(t, 2)
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		return nil, errors.New("split boom")
	}
	before := m.Ownership()
	if _, err := m.AddAgent(context.Background(), panes); err == nil {
		t.Fatal("expected split failure")
	}
	after := m.Ownership()
	if !reflect.DeepEqual(before.CreatedPaneIDs(), after.CreatedPaneIDs()) {
		t.Fatalf("ownership changed on failure: %v -> %v", before.CreatedPaneIDs(), after.CreatedPaneIDs())
	}
	_ = sim
}

func TestAddRatioFailureRollsBackCandidate(t *testing.T) {
	sim, c, m, panes := setupSim(t, 2)
	// The first AddAgent (2->3) does split down then ratio; fail the ratio.
	c.RatioFn = func(ctx context.Context, req herdr.SetSplitRatioRequest) error {
		return errors.New("ratio boom")
	}
	if _, err := m.AddAgent(context.Background(), panes); err == nil {
		t.Fatal("expected ratio failure")
	}
	own := m.Ownership()
	// The candidate must be closed and removed from ownership.
	if len(own.CreatedPaneIDs()) != 2 {
		t.Fatalf("ownership = %+v, want exactly 2 panes", own.CreatedPaneIDs())
	}
	// Reading order unchanged (candidate closed).
	if got := sim.readingOrder(); !reflect.DeepEqual(got, panes) {
		t.Fatalf("reading order = %v, want %v", got, panes)
	}
}

func TestCandidateOwnedImmediately(t *testing.T) {
	sim, c, m, panes := setupSim(t, 2)
	_ = sim
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		id := sim.split(req.TargetPaneID, req.Direction, *req.Ratio)
		// At this point (before the manager registers it) the ownership must
		// not yet include it; after AddAgent returns it must.
		return &herdr.PaneInfo{PaneID: id}, nil
	}
	newPane, err := m.AddAgent(context.Background(), panes)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Ownership().Owns(newPane) {
		t.Fatal("candidate must be owned immediately after split")
	}
}

func TestSourcePaneNeverOwnedOrClosed(t *testing.T) {
	_, c, m, panes := setupSim(t, 4)
	if m.Ownership().Owns("source") {
		t.Fatal("source pane must never be owned")
	}
	if err := m.RemoveAgent(context.Background(), panes, panes[0]); err != nil {
		t.Fatal(err)
	}
	for _, id := range c.Closes {
		if id == "source" {
			t.Fatal("source pane must never be closed")
		}
	}
}

func TestShutdownClosesAllOwnedReverseOrder(t *testing.T) {
	sim, c, m, panes := setupSim(t, 4)
	_ = sim
	// Add an uncommitted candidate (2->3 style), then shutdown must close it too.
	cand, err := m.AddAgent(context.Background(), panes[:3])
	if err != nil {
		t.Fatal(err)
	}
	c.Closes = nil
	if err := m.CloseCreatedPanes(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Creation order: p2, p3, p4, p5, candidate. Reverse close order.
	want := []string{cand, panes[3], panes[2], panes[1], panes[0]}
	if !reflect.DeepEqual(c.Closes, want) {
		t.Fatalf("closes = %v, want %v", c.Closes, want)
	}
}

func TestManagerNeverCallsLayoutApply(t *testing.T) {
	sim, c, m, panes := setupSim(t, 4)
	_ = sim
	_ = m.RemoveAgent(context.Background(), panes, panes[1])
	_, _ = m.AddAgent(context.Background(), []string{panes[0], panes[2], panes[3]})
	for _, call := range c.Calls() {
		if call == "apply" {
			t.Fatal("layout.apply must never be used")
		}
	}
}

func TestInitialSplitUsesSevenRowBottomTarget(t *testing.T) {
	sim := newSim(240, 30)
	c := simClient(sim)
	m := New(c, "source", "/cwd", 30)
	if _, err := m.Create(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	wantRatio := (30.0 - float64(config.BottomHeightTarget)) / 30.0
	if got := sim.root.split.ratio; math.Abs(got-wantRatio) > 1e-9 {
		t.Fatalf("initial split ratio = %v, want %v", got, wantRatio)
	}
	src := sim.find("source")
	if src == nil {
		t.Fatal("source pane not found")
	}
	if got, want := src.rect[3], 7; math.Abs(float64(got-want)) > 1 {
		t.Fatalf("bottom pane height = %d, want ~7", got)
	}
}

func TestFiftyEightAndFiftyNineRowTabsKeepAboutSevenRowBottom(t *testing.T) {
	// Regression: with TopRatioMax = 0.85 the 58/59-row tabs were clamped
	// early and rendered a 9-row source pane. The bottom pane must stay in
	// the allowed 6..8 row band for these normal terminal heights.
	for _, h := range []int{58, 59} {
		sim := newSim(240, h)
		c := simClient(sim)
		m := New(c, "source", "/cwd", h)
		if _, err := m.Create(context.Background(), 1); err != nil {
			t.Fatalf("h=%d: create: %v", h, err)
		}
		src := sim.find("source")
		if src == nil {
			t.Fatalf("h=%d: source pane not found", h)
		}
		got := src.rect[3]
		if got < 6 || got > 8 {
			t.Fatalf("h=%d: bottom pane height = %d, want 6..8", h, got)
		}
	}
}
