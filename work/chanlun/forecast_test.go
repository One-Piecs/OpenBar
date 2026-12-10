package chanlun

import (
	"math"
	"slices"
	"testing"

	"candle/market"
)

func testAvailableAt(b ForecastBar, interval string) int64 {
	if b.T <= 0 { return math.MaxInt64 }
	if b.Open { return b.T }
	switch interval {
	case "1h": return b.T + 3600_000
	case "4h": return b.T + 14400_000
	default: return b.T
	}
}

func testBuildForecast(bars []ForecastBar, analysis ForecastAnalysis, ctx ForecastContext) Forecast {
	return BuildForecast(bars, analysis, ctx, testAvailableAt)
}

const forecastStartMs int64 = 1735689600_000 // 2025-01-01T00:00:00Z

func forecastBar(i int, close, low, high float64) ForecastBar {
	return ForecastBar{
		Bar: market.Bar{
			T: forecastStartMs + int64(i)*3600_000,
			O: close,
			H: high,
			L: low,
			C: close,
			V: 100,
		},
		Open: false,
	}
}

func forecastFlatBars(n int, price float64) []ForecastBar {
	bars := make([]ForecastBar, n)
	for i := range n {
		bars[i] = forecastBar(i, price, price*0.99, price*1.01)
	}
	return bars
}

func rawMarketBars(bars []ForecastBar) []market.Bar {
	out := make([]market.Bar, len(bars))
	for i, b := range bars {
		out[i] = b.Bar
	}
	return out
}

func forecastDefaultCtx() ForecastContext {
	return ForecastContext{
		Market:     "crypto",
		Symbol:     "BTCUSDT",
		Interval:   "1h",
		Source:     "Binance",
		Adjustment: "raw",
	}
}

func forecastStructuredFixture(longBias int) ([]ForecastBar, ForecastAnalysis) {
	bars := forecastFlatBars(50, 100)
	bars[30] = forecastBar(30, 100, 99, 107)
	bars[36] = forecastBar(36, 100, 98, 101)
	bars[37] = forecastBar(37, 100, 99, 102)
	raw := rawMarketBars(bars)
	analysis := ForecastAnalysis{
		Chart: Chart{
			Pivots: []Pivot{
				{Point: Point{Index: 30, Price: 107}, Top: true, Known: 32},
				{Point: Point{Index: 36, Price: 98}, Top: false, Known: 38},
				{Point: Point{Index: 37, Price: 102}, Top: true, Known: 39},
			},
		},
		Bias:           Bias{Long: longBias, Samples: len(bars)},
		LastClosedTime: raw[len(raw)-1].T,
		RuleVersion:    AnalysisRuleVersion,
	}
	return bars, analysis
}

func forecastWithHigherFixture(longBias int, higherDir int) ([]ForecastBar, ForecastAnalysis) {
	bars, analysis := forecastStructuredFixture(longBias)
	raw := rawMarketBars(bars)
	ctx := forecastDefaultCtx()
	asOf := testAvailableAt(bars[len(bars)-1], ctx.Interval)
	ev := EvaluateEvidence(raw, ctx.Symbol, ctx.Interval)
	higher := Higher{
		Interval:  "4h",
		Status:    "ready",
		Direction: higherDir,
		Bars:      50,
		AsOf:      asOf - 7200_000,
	}
	input := &SnapshotInput{
		Market:     ctx.Market,
		Interval:   ctx.Interval,
		Symbol:     ctx.Symbol,
		Source:     ctx.Source,
		Adjustment: ctx.Adjustment,
		Count:      len(raw),
		FirstTime:  raw[0].T,
		LastBar:    raw[len(raw)-1],
		HasLastBar: true,
	}
	snap := BuildConfluenceSnapshot(raw, ctx.Symbol, ctx.Interval, ev, higher, input, asOf)
	snap.LongStatus = "mixed"
	snap.ShortStatus = "mixed"
	analysis.Confluence = snap
	return bars, analysis
}

func assertForecastSideGeometry(t *testing.T, s ForecastSide) {
	t.Helper()
	if s.Status != "ready" {
		t.Fatalf("expected ready side, got %+v", s)
	}
	for _, v := range []float64{s.ZoneLow, s.ZoneHigh, s.TriggerPrice, s.InvalidationPrice, s.Targets[0].Price, s.Targets[1].Price} {
		if !Positive(v) {
			t.Fatalf("non-positive geometry in %+v", s)
		}
	}
	if s.ZoneLow > s.TriggerPrice || s.TriggerPrice > s.ZoneHigh {
		t.Fatalf("trigger outside zone: %+v", s)
	}
	if s.Side == "long" {
		if !(s.InvalidationPrice < s.ZoneLow && s.ZoneLow <= s.ZoneHigh && s.ZoneHigh < s.Targets[0].Price && s.Targets[0].Price < s.Targets[1].Price) {
			t.Fatalf("invalid long geometry: %+v", s)
		}
	} else {
		if !(s.InvalidationPrice > s.ZoneHigh && s.ZoneHigh >= s.ZoneLow && s.ZoneLow > s.Targets[0].Price && s.Targets[0].Price > s.Targets[1].Price) {
			t.Fatalf("invalid short geometry: %+v", s)
		}
	}
}

func assertForecastReady(t *testing.T, f Forecast) {
	t.Helper()
	if f.Status != "ready" {
		t.Fatalf("expected ready forecast, got %+v", f)
	}
	assertForecastSideGeometry(t, f.Long)
	assertForecastSideGeometry(t, f.Short)
}

func TestChanForecastLevelsAndTargets(t *testing.T) {
	bars, a := forecastStructuredFixture(70)
	f := testBuildForecast(bars, a, forecastDefaultCtx())
	assertForecastReady(t, f)
	if f.ReferencePrice != 100 || f.Support == nil || f.Support.Price != 98 || f.Resistance == nil || f.Resistance.Price != 102 {
		t.Fatalf("unexpected reference/support/resistance: %+v", f)
	}
	if f.Direction != "long" || f.Long.Kind != "pullback" || f.Long.TriggerRule != "touch-then-close-above" {
		t.Fatalf("unexpected long scenario: %+v", f.Long)
	}
	if f.Long.ZoneHigh >= f.ReferencePrice || f.Long.Targets[0].Price != 102 || f.Long.Targets[1].Price != 107 {
		t.Fatalf("unexpected long levels/targets: %+v", f.Long)
	}
	if f.Long.Targets[0].Estimated || f.Long.Targets[1].Estimated || f.Long.Targets[0].Source != "confirmed-fractal" {
		t.Fatalf("expected non-estimated confirmed-fractal targets: %+v", f.Long.Targets)
	}
	if f.Short.Kind != "breakdown" || f.Short.TriggerRule != "close-below" || f.Short.ZoneHigh >= f.ReferencePrice {
		t.Fatalf("unexpected short scenario: %+v", f.Short)
	}
}

func TestChanForecastShortReboundAndTriggerWidth(t *testing.T) {
	bars, a := forecastStructuredFixture(30)
	f := testBuildForecast(bars, a, forecastDefaultCtx())
	assertForecastReady(t, f)
	if f.Direction != "short" || f.Short.Kind != "rebound" || f.Short.TriggerRule != "touch-then-close-below" {
		t.Fatalf("unexpected short rebound: %+v", f.Short)
	}
	if f.Short.ZoneLow <= 100 || f.Long.Kind != "breakout" || f.Long.ZoneLow <= 100 {
		t.Fatalf("unexpected rebound/breakout zones: long=%+v short=%+v", f.Long, f.Short)
	}
	for _, bias := range []int{70, 30} {
		b2, a2 := forecastStructuredFixture(bias)
		f2 := testBuildForecast(b2, a2, forecastDefaultCtx())
		assertForecastReady(t, f2)
		plan := f2.Long
		if bias == 30 {
			plan = f2.Short
		}
		if !(plan.TriggerPrice > plan.ZoneLow && plan.TriggerPrice < plan.ZoneHigh) {
			t.Fatalf("trigger lacks usable band width: %+v", plan)
		}
		if plan.TriggerPrice != plan.Anchor.Price {
			t.Fatalf("retest trigger %v != anchor %v", plan.TriggerPrice, plan.Anchor.Price)
		}
	}
}

func TestChanForecastNeutralStaysNeutralWithAlignedConfluence(t *testing.T) {
	bars, a := forecastWithHigherFixture(50, 1)
	a.Confluence.LongStatus = "aligned"
	f := testBuildForecast(bars, a, forecastDefaultCtx())
	assertForecastReady(t, f)
	if f.Direction != "neutral" || !slices.Equal(f.ReasonCodes, []string{"balanced"}) {
		t.Fatalf("expected calm balanced neutral, got dir=%s reasons=%v", f.Direction, f.ReasonCodes)
	}
	if f.Support.Source != "confirmed-fractal" || f.Resistance.Source != "confirmed-fractal" {
		t.Fatalf("unexpected support/resistance sources: %+v %+v", f.Support, f.Resistance)
	}
}

func TestChanForecastConfluenceVetoAndExclusions(t *testing.T) {
	bars, a := forecastWithHigherFixture(70, -1)
	a.Confluence.LongStatus = "opposed"
	opposed := testBuildForecast(bars, a, forecastDefaultCtx())
	if opposed.Direction != "neutral" || !slices.Contains(opposed.ReasonCodes, "confluence-opposed") {
		t.Fatalf("expected confluence-opposed veto, got dir=%s reasons=%v", opposed.Direction, opposed.ReasonCodes)
	}
	a.Confluence.AsOf += 3600_000
	future := testBuildForecast(bars, a, forecastDefaultCtx())
	if future.Direction != "long" || slices.Contains(future.ReasonCodes, "confluence-opposed") {
		t.Fatalf("future confluence should be excluded, got dir=%s reasons=%v", future.Direction, future.ReasonCodes)
	}

	for _, kind := range []string{"error", "insufficient", "wrong-interval", "future", "neutral", "same-side", "other-symbol"} {
		b2, a2 := forecastWithHigherFixture(70, -1)
		a2.Confluence.LongStatus = "opposed"
		switch kind {
		case "error", "insufficient":
			a2.Confluence.Higher.Status = kind
		case "wrong-interval":
			a2.Confluence.Higher.Interval = "1d"
		case "future":
			a2.Confluence.Higher.AsOf = a2.Confluence.AsOf + 1
		case "neutral":
			a2.Confluence.Higher.Direction = 0
		case "same-side":
			a2.Confluence.Higher.Direction = 1
		case "other-symbol":
			a2.Confluence.Input.Symbol = "ETHUSDT"
		}
		f := testBuildForecast(b2, a2, forecastDefaultCtx())
		if f.Direction != "long" || slices.Contains(f.ReasonCodes, "confluence-opposed") {
			t.Fatalf("%s: should not veto, got %+v", kind, f)
		}
		if kind == "other-symbol" && f.Timeframe.Reason != "snapshot-mismatch" {
			t.Fatalf("other-symbol expected snapshot-mismatch, got %+v", f.Timeframe)
		}
	}
}

func TestChanForecastPrefixMismatch(t *testing.T) {
	bars, a := forecastStructuredFixture(70)
	raw := rawMarketBars(bars)
	ctx := forecastDefaultCtx()
	a.Input = &SnapshotInput{
		Market:     ctx.Market,
		Interval:   ctx.Interval,
		Symbol:     ctx.Symbol,
		Source:     ctx.Source,
		Adjustment: ctx.Adjustment,
		Count:      len(raw),
		FirstTime:  raw[0].T,
		LastBar:    raw[len(raw)-1],
		HasLastBar: true,
	}
	if testBuildForecast(bars, a, ctx).Direction != "long" {
		t.Fatal("expected matching prefix to stay long")
	}

	mismatches := []struct {
		bars []ForecastBar
		ctx  ForecastContext
	}{
		{bars, ForecastContext{Market: "crypto", Symbol: "ETHUSDT", Interval: "1h", Source: "Binance", Adjustment: "raw"}},
		{bars, ForecastContext{Market: "us", Symbol: "BTCUSDT", Interval: "1h", Source: "Binance", Adjustment: "raw"}},
		{bars, ForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "4h", Source: "Binance", Adjustment: "raw"}},
		{bars, ForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "1h", Source: "Kraken", Adjustment: "raw"}},
		{bars, ForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "1h", Source: "Binance", Adjustment: "adjusted"}},
		{bars[1:], ctx},
	}
	revised := slices.Clone(bars)
	revised[len(revised)-1].V++
	mismatches = append(mismatches, struct {
		bars []ForecastBar
		ctx  ForecastContext
	}{revised, ctx})

	for i, tc := range mismatches {
		f := testBuildForecast(tc.bars, a, tc.ctx)
		if f.Direction != "neutral" || f.Mode != "volatility" || !slices.Contains(f.NoticeCodes, "analysis-prefix-mismatch") {
			t.Fatalf("case %d: expected mismatch volatility fallback, got %+v", i, f)
		}
		if !f.Support.Estimated || !f.Resistance.Estimated {
			t.Fatalf("case %d: expected estimated support/resistance", i)
		}
	}
}

