package ui

import (
	"math"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
)

func TestSessionStatsPriceOneHourCacheWrites(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	usage := core.Usage{CacheWriteTokens: 1_000_000, CacheWrite1hTokens: 1_000_000}
	stats := NewSessionStats()
	stats.SetModel("claude-opus-5")
	stats.AddRequestUsage(usage)
	stats.AddCompactionUsage(usage)
	cost, err := EstimateSessionStatsCost(stats, "")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(cost-20) > 1e-9 { // two writes at 2x the $5 input price
		t.Fatalf("cost = %g, want 20", cost)
	}
	if got := PriceAggregateUsage("claude-opus-5", usage).CostUSD; math.Abs(got-10) > 1e-9 {
		t.Fatalf("aggregate cost = %g, want 10", got)
	}
	if event := UsageEvent(usage); event.Write1hTokens != 1_000_000 {
		t.Fatalf("event = %+v", event)
	}
}
