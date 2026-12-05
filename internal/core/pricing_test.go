package core

import (
	"math"
	"testing"
	"time"
)

func TestComputeCostSeparatesCacheBuckets(t *testing.T) {
	p := Price{InputPerMTok: 2, OutputPerMTok: 10, CacheWritePerMTok: 2.5, CacheReadPerMTok: 0.1}
	u := Usage{InputTokens: 800, OutputTokens: 500, CacheWriteTokens: 100, CacheReadTokens: 200}
	c := ComputeCost(p, u, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	want := 800.0/1e6*2 + 500.0/1e6*10 + 100.0/1e6*2.5 + 200.0/1e6*0.1
	if math.Abs(c.Total-want) > 1e-15 {
		t.Fatalf("total %.18f want %.18f", c.Total, want)
	}
	if c.Input != 800.0/1e6*2 || c.CacheRead != 200.0/1e6*0.1 {
		t.Fatalf("buckets not itemised: %+v", c)
	}
}

func TestTieredPricingUsesWholeRequest(t *testing.T) {
	p := Price{
		Tiers: []PriceTier{
			{UpTo: 100_000, InputPerMTok: 0.1, OutputPerMTok: 0.5},
			{UpTo: 0, InputPerMTok: 0.5, OutputPerMTok: 2.5},
		},
	}
	small := ComputeCost(p, Usage{InputTokens: 50_000, OutputTokens: 1000}, time.Now())
	big := ComputeCost(p, Usage{InputTokens: 150_000, OutputTokens: 1000}, time.Now())
	if math.Abs(small.Total-(50_000.0/1e6*0.1+1000.0/1e6*0.5)) > 1e-15 {
		t.Fatalf("small tier wrong: %+v", small)
	}
	if math.Abs(big.Total-(150_000.0/1e6*0.5+1000.0/1e6*2.5)) > 1e-15 {
		t.Fatalf("large tier wrong: %+v", big)
	}
}

func TestTimeWindowCrossesMidnight(t *testing.T) {
	p := Price{InputPerMTok: 1, TimeWindows: []TimeWindow{{Start: "22:00", End: "08:00", TZ: "UTC", Multiplier: 0.5}}}
	at := func(h int) Cost {
		return ComputeCost(p, Usage{InputTokens: 1_000_000}, time.Date(2026, 12, 3, h, 0, 0, 0, time.UTC))
	}
	if at(23).Total != 0.5 {
		t.Fatalf("23:00 not off-peak: %v", at(23).Total)
	}
	if at(3).Total != 0.5 {
		t.Fatalf("03:00 not off-peak: %v", at(3).Total)
	}
	if at(12).Total != 1 {
		t.Fatalf("12:00 discounted: %v", at(12).Total)
	}
}
