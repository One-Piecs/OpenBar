package main

import (
	"math"
	"testing"
	"time"

	"candle/market"
)

func TestBenchmarkAndDaysUntil(t *testing.T) {
	if got := BenchmarkSymbolFor("US:AAPL"); got != "US:SPY" {
		t.Fatalf("US:AAPL bench = %q", got)
	}
	if got := BenchmarkSymbolFor("US:SPY"); got != "" {
		t.Fatalf("US:SPY bench = %q, want empty", got)
	}
	if got := BenchmarkSymbolFor("HKEX:00700"); got != "HKEX:02800" {
		t.Fatalf("HKEX:00700 bench = %q", got)
	}
	if got := BenchmarkSymbolFor("SSE:600519"); got != "SSE:000300" {
		t.Fatalf("SSE:600519 bench = %q", got)
	}
	if got := BenchmarkSymbolFor("SSE:000300"); got != "" {
		t.Fatalf("SSE:000300 bench = %q", got)
	}
	if got := BenchmarkSymbolFor("BTCUSDT"); got != "" {
		t.Fatalf("BTCUSDT bench = %q", got)
	}

	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	if d, ok := DaysUntilDate("2027-01-28", now); !ok || d != 45 {
		t.Fatalf("DaysUntilDate future = (%d, %v), want (45, true)", d, ok)
	}
	if d, ok := DaysUntilDate("2026-12-10", now); ok {
		t.Fatalf("DaysUntilDate past = (%d, %v), want false", d, ok)
	}
}

func TestStockAnalyticsRisingFallingBetaAndSeasonality(t *testing.T) {
	// Generate ~450 trading days across 2025-2026 so 1W/1M/3M/6M/YTD/1Y, Beta, Seasonality, and MAs(200) all engage.
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	var rising []market.Bar
	var bench []market.Bar
	sPrice := 100.0
	bPrice := 100.0
	dayCount := 0
	for d := start; !d.After(time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		dayCount++
		rb := 0.001 + 0.002*math.Sin(float64(dayCount)*0.3)
		rs := 2.0 * rb
		bPrice *= 1 + rb
		sPrice *= 1 + rs
		rising = append(rising, market.Bar{
			T: d.UnixMilli(),
			O: sPrice * 0.995,
			H: sPrice * 1.005,
			L: sPrice * 0.99,
			C: sPrice,
			V: float64(1000 + dayCount),
		})
		bench = append(bench, market.Bar{
			T: d.UnixMilli(),
			O: bPrice,
			H: bPrice,
			L: bPrice,
			C: bPrice,
			V: 5000,
		})
	}

	a := ComputeStockAnalytics(rising, bench, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	if a.AvgVolume30D <= 0 || a.LatestVolume <= a.AvgVolume30D {
		t.Fatalf("unexpected volumes: latest=%v avg30=%v", a.LatestVolume, a.AvgVolume30D)
	}
	if len(a.Performance) != 6 {
		t.Fatalf("perf len = %d, want 6", len(a.Performance))
	}
	for _, p := range a.Performance {
		if !p.Valid || p.ChangePct <= 0 {
			t.Fatalf("expected positive valid performance for rising series: %+v", p)
		}
	}
	if a.Beta1Y == nil || math.Abs(*a.Beta1Y-2.0) > 0.02 {
		t.Fatalf("Beta1Y = %v, want ~2.0", a.Beta1Y)
	}
	if len(a.Seasonality) != 2 || a.Seasonality[0].Year != 2026 || a.Seasonality[1].Year != 2025 {
		t.Fatalf("seasonality years = %+v", a.Seasonality)
	}
	if a.Technicals.Buy <= a.Technicals.Sell || (a.Technicals.Verdict != "buy" && a.Technicals.Verdict != "strong_buy") {
		t.Fatalf("rising technicals = %+v", a.Technicals)
	}

	// Falling series should produce sell / strong_sell.
	falling := make([]market.Bar, len(rising))
	fp := 500.0
	for i, b := range rising {
		fp *= 0.996
		falling[i] = market.Bar{T: b.T, O: fp * 1.002, H: fp * 1.005, L: fp * 0.995, C: fp, V: 2000}
	}
	aFall := ComputeStockAnalytics(falling, nil, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	if aFall.Beta1Y != nil {
		t.Fatalf("expected nil Beta1Y without benchmark")
	}
	if aFall.Technicals.Sell <= aFall.Technicals.Buy || (aFall.Technicals.Verdict != "sell" && aFall.Technicals.Verdict != "strong_sell") {
		t.Fatalf("falling technicals = %+v", aFall.Technicals)
	}
}
