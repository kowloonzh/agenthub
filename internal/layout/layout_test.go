package layout

import (
	"context"
	"errors"
	"testing"

	"github.com/kowloonzh/agenthub/internal/domain"
	"github.com/kowloonzh/agenthub/internal/herdr"
	"github.com/kowloonzh/agenthub/internal/herdrmock"
)

func TestCreateSuccessMappingAndOrder(t *testing.T) {
	c := &herdrmock.Client{}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		if req.Direction == herdr.SplitDown {
			return &herdr.PaneInfo{PaneID: "p1"}, nil
		}
		return &herdr.PaneInfo{PaneID: "p2"}, nil
	}
	c.SwapFn = func(ctx context.Context, s, d string) (*herdr.SwapResult, error) {
		return &herdr.SwapResult{Changed: true}, nil
	}

	m := New(c, "p0", "/cwd", 61)
	own, err := m.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if own.SourcePaneID != "p0" || own.CodexPaneID != "p1" || own.ClaudePaneID != "p2" {
		t.Fatalf("ownership = %+v", own)
	}

	want := []string{"split:down", "swap", "split:right"}
	got := c.Calls()
	if len(got) != len(want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("calls = %v, want %v", got, want)
		}
	}
}

func TestFirstSplitFailureClosesNothing(t *testing.T) {
	c := &herdrmock.Client{}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		return nil, errors.New("boom")
	}

	m := New(c, "p0", "/cwd", 61)
	_, err := m.Create(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if len(c.Closes) != 0 {
		t.Fatalf("closes = %v, want none", c.Closes)
	}
}

func TestSwapFailureRollsBackFirstPane(t *testing.T) {
	c := &herdrmock.Client{}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		return &herdr.PaneInfo{PaneID: "p1"}, nil
	}
	c.SwapFn = func(ctx context.Context, s, d string) (*herdr.SwapResult, error) {
		return nil, errors.New("swap boom")
	}

	m := New(c, "p0", "/cwd", 61)
	_, err := m.Create(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if got := c.Closes; len(got) != 1 || got[0] != "p1" {
		t.Fatalf("closes = %v, want [p1]", got)
	}
}

func TestSecondSplitFailureRollsBackFirstPane(t *testing.T) {
	c := &herdrmock.Client{}
	c.SplitFn = func(ctx context.Context, req herdr.SplitRequest) (*herdr.PaneInfo, error) {
		if req.Direction == herdr.SplitDown {
			return &herdr.PaneInfo{PaneID: "p1"}, nil
		}
		return nil, errors.New("split right boom")
	}
	c.SwapFn = func(ctx context.Context, s, d string) (*herdr.SwapResult, error) {
		return &herdr.SwapResult{Changed: true}, nil
	}

	m := New(c, "p0", "/cwd", 61)
	_, err := m.Create(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if got := c.Closes; len(got) != 1 || got[0] != "p1" {
		t.Fatalf("closes = %v, want [p1]", got)
	}
}

func TestCloseCreatedPanesNeverClosesSourceAndIsRepeatable(t *testing.T) {
	c := &herdrmock.Client{}
	m := New(c, "p0", "/cwd", 61)

	own := domain.PaneOwnership{SourcePaneID: "p0", CodexPaneID: "p1", ClaudePaneID: "p2"}
	if err := m.CloseCreatedPanes(context.Background(), own); err != nil {
		t.Fatal(err)
	}
	if err := m.CloseCreatedPanes(context.Background(), own); err != nil {
		t.Fatal(err)
	}

	want := []string{"p2", "p1", "p2", "p1"}
	got := c.Closes
	if len(got) != len(want) {
		t.Fatalf("closes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("closes = %v, want %v", got, want)
		}
		if got[i] == "p0" {
			t.Fatal("source pane must never be closed")
		}
	}
}

func TestTopRatioBoundedForTinyTerminal(t *testing.T) {
	m := New(nil, "p0", "/cwd", 5)
	if r := m.TopRatio(); r < 0.65 || r > 0.85 {
		t.Fatalf("top ratio = %v, want within [0.65, 0.85]", r)
	}
}
