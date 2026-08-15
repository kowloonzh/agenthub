package config

import (
	"testing"

	"github.com/kowloonzh/agenthub/internal/domain"
)

func TestAgentsOrder(t *testing.T) {
	a := Agents()
	if len(a) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(a))
	}
	if a[0] != domain.KindCodex || a[1] != domain.KindClaude {
		t.Fatalf("expected [codex claude], got %v", a)
	}
}

func TestTopRatio(t *testing.T) {
	cases := []struct {
		height int
		want   float64
	}{
		{0, TopRatioMax},
		{-1, TopRatioMax},
		{61, 0.8032786885245902}, // (61-12)/61
		{40, 0.7},                // (40-12)/40
		{20, 0.65},               // (20-12)/20=0.4 -> clamped to min
		{100, 0.85},              // (100-12)/100=0.88 -> clamped to max
	}
	for _, tc := range cases {
		got := TopRatio(tc.height)
		if got < tc.want-1e-9 || got > tc.want+1e-9 {
			t.Fatalf("TopRatio(%d) = %v, want %v", tc.height, got, tc.want)
		}
	}
}
