package main

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"candle/lang"
	"candle/market"
)

const forecastStartMs int64 = 1735689600_000 // 2025-01-01T00:00:00Z

func forecastBar(i int, close, low, high float64) chanForecastBar {
	return chanForecastBar{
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

func forecastFlatBars(n int, price float64) []chanForecastBar {
	bars := make([]chanForecastBar, n)
	for i := range n {
		bars[i] = forecastBar(i, price, price*0.99, price*1.01)
	}
	return bars
}

func rawMarketBars(bars []chanForecastBar) []market.Bar {
	out := make([]market.Bar, len(bars))
	for i, b := range bars {
		out[i] = b.Bar
	}
	return out
}

func forecastDefaultCtx() chanForecastContext {
	return chanForecastContext{
		Market:     "crypto",
		Symbol:     "BTCUSDT",
		Interval:   "1h",
		Source:     "Binance",
		Adjustment: "raw",
	}
}

func forecastStructuredFixture(longBias int) ([]chanForecastBar, chanForecastAnalysis) {
	bars := forecastFlatBars(50, 100)
	bars[30] = forecastBar(30, 100, 99, 107)
	bars[36] = forecastBar(36, 100, 98, 101)
	bars[37] = forecastBar(37, 100, 99, 102)
	raw := rawMarketBars(bars)
	analysis := chanForecastAnalysis{
		Chart: chanChart{
			Pivots: []chanPivot{
				{Point: chanPoint{Index: 30, Price: 107}, Top: true, Known: 32},
				{Point: chanPoint{Index: 36, Price: 98}, Top: false, Known: 38},
				{Point: chanPoint{Index: 37, Price: 102}, Top: true, Known: 39},
			},
		},
		Bias:           chanBias{Long: longBias, Samples: len(bars)},
		LastClosedTime: raw[len(raw)-1].T,
		RuleVersion:    chanAnalysisRuleVersion,
	}
	return bars, analysis
}

func forecastWithHigherFixture(longBias int, higherDir int) ([]chanForecastBar, chanForecastAnalysis) {
	bars, analysis := forecastStructuredFixture(longBias)
	raw := rawMarketBars(bars)
	ctx := forecastDefaultCtx()
	asOf := chanBarAvailableAt(bars[len(bars)-1], ctx.Interval)
	ev := chanEvidence(raw, ctx.Symbol, ctx.Interval)
	higher := chanHigher{
		Interval:  "4h",
		Status:    "ready",
		Direction: higherDir,
		Bars:      50,
		AsOf:      asOf - 7200_000,
	}
	input := &chanSnapshotInput{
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
	snap := buildChanConfluenceSnapshot(raw, ctx.Symbol, ctx.Interval, ev, higher, input, asOf)
	snap.LongStatus = "mixed"
	snap.ShortStatus = "mixed"
	analysis.Confluence = snap
	return bars, analysis
}

func assertForecastSideGeometry(t *testing.T, s chanForecastSide) {
	t.Helper()
	if s.Status != "ready" {
		t.Fatalf("expected ready side, got %+v", s)
	}
	for _, v := range []float64{s.ZoneLow, s.ZoneHigh, s.TriggerPrice, s.InvalidationPrice, s.Targets[0].Price, s.Targets[1].Price} {
		if !chanPositive(v) {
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

func assertForecastReady(t *testing.T, f chanForecast) {
	t.Helper()
	if f.Status != "ready" {
		t.Fatalf("expected ready forecast, got %+v", f)
	}
	assertForecastSideGeometry(t, f.Long)
	assertForecastSideGeometry(t, f.Short)
}

func TestChanForecastLevelsAndTargets(t *testing.T) {
	bars, a := forecastStructuredFixture(70)
	f := buildChanForecast(bars, a, forecastDefaultCtx())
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
	f := buildChanForecast(bars, a, forecastDefaultCtx())
	assertForecastReady(t, f)
	if f.Direction != "short" || f.Short.Kind != "rebound" || f.Short.TriggerRule != "touch-then-close-below" {
		t.Fatalf("unexpected short rebound: %+v", f.Short)
	}
	if f.Short.ZoneLow <= 100 || f.Long.Kind != "breakout" || f.Long.ZoneLow <= 100 {
		t.Fatalf("unexpected rebound/breakout zones: long=%+v short=%+v", f.Long, f.Short)
	}
	for _, bias := range []int{70, 30} {
		b2, a2 := forecastStructuredFixture(bias)
		f2 := buildChanForecast(b2, a2, forecastDefaultCtx())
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
	f := buildChanForecast(bars, a, forecastDefaultCtx())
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
	opposed := buildChanForecast(bars, a, forecastDefaultCtx())
	if opposed.Direction != "neutral" || !slices.Contains(opposed.ReasonCodes, "confluence-opposed") {
		t.Fatalf("expected confluence-opposed veto, got dir=%s reasons=%v", opposed.Direction, opposed.ReasonCodes)
	}
	a.Confluence.AsOf += 3600_000
	future := buildChanForecast(bars, a, forecastDefaultCtx())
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
		f := buildChanForecast(b2, a2, forecastDefaultCtx())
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
	a.Input = &chanSnapshotInput{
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
	if buildChanForecast(bars, a, ctx).Direction != "long" {
		t.Fatal("expected matching prefix to stay long")
	}

	mismatches := []struct {
		bars []chanForecastBar
		ctx  chanForecastContext
	}{
		{bars, chanForecastContext{Market: "crypto", Symbol: "ETHUSDT", Interval: "1h", Source: "Binance", Adjustment: "raw"}},
		{bars, chanForecastContext{Market: "us", Symbol: "BTCUSDT", Interval: "1h", Source: "Binance", Adjustment: "raw"}},
		{bars, chanForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "4h", Source: "Binance", Adjustment: "raw"}},
		{bars, chanForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "1h", Source: "Kraken", Adjustment: "raw"}},
		{bars, chanForecastContext{Market: "crypto", Symbol: "BTCUSDT", Interval: "1h", Source: "Binance", Adjustment: "adjusted"}},
		{bars[1:], ctx},
	}
	revised := slices.Clone(bars)
	revised[len(revised)-1].V++
	mismatches = append(mismatches, struct {
		bars []chanForecastBar
		ctx  chanForecastContext
	}{revised, ctx})

	for i, tc := range mismatches {
		f := buildChanForecast(tc.bars, a, tc.ctx)
		if f.Direction != "neutral" || f.Mode != "volatility" || !slices.Contains(f.NoticeCodes, "analysis-prefix-mismatch") {
			t.Fatalf("case %d: expected mismatch volatility fallback, got %+v", i, f)
		}
		if !f.Support.Estimated || !f.Resistance.Estimated {
			t.Fatalf("case %d: expected estimated support/resistance", i)
		}
	}
}

func TestChanForecastRegimeAndLiveFormingBar(t *testing.T) {
	bars, a := forecastStructuredFixture(70)
	f := buildChanForecast(bars, a, forecastDefaultCtx())
	if f.ModelVersion != chanForecastModelVersion || f.ParamVersion != chanForecastParamVersion || f.AnalysisVersion != chanAnalysisRuleVersion {
		t.Fatalf("unexpected versions: %+v", f)
	}
	wantRegime := evaluateChanRegime(bars, f.AsOf)
	if f.Regime != wantRegime || f.Regime.Samples != 50 || f.Regime.Status != "ready" {
		t.Fatalf("regime mismatch: got=%+v want=%+v", f.Regime, wantRegime)
	}

	// Verify regime states explicitly.
	var trendUp, trendDown, rangeBars, volatileBars []chanForecastBar
	for i := range 70 {
		p := 100.0 + float64(i)*2
		trendUp = append(trendUp, forecastBar(i, p, p-0.5, p+0.5))
		pd := 300.0 - float64(i)*2
		trendDown = append(trendDown, forecastBar(i, pd, pd-0.5, pd+0.5))
		alt := 100.0 + float64(i%2)*0.4
		rangeBars = append(rangeBars, forecastBar(i, alt, alt-0.5, alt+0.5))
		volatileBars = append(volatileBars, forecastBar(i, 100, 92, 108))
	}
	if r := evaluateChanRegime(trendUp, 0); r.State != "trend" || r.Direction != "long" {
		t.Fatalf("expected upward trend, got %+v", r)
	}
	if r := evaluateChanRegime(trendDown, 0); r.State != "trend" || r.Direction != "short" {
		t.Fatalf("expected downward trend, got %+v", r)
	}
	if r := evaluateChanRegime(rangeBars, 0); r.State != "range" || r.Direction != "neutral" {
		t.Fatalf("expected range, got %+v", r)
	}
	if r := evaluateChanRegime(volatileBars, 0); r.State != "volatile" {
		t.Fatalf("expected volatile, got %+v", r)
	}
	if r := evaluateChanRegime(bars[:27], 0); r.Status != "insufficient" || r.State != "transition" {
		t.Fatalf("expected <28 bars insufficient, got %+v", r)
	}

	// Live forming bar updates reference price and levels without changing ATR, regime or confirmed structure.
	forming := forecastBar(50, 105, 94, 120)
	forming.Open = true
	live := buildChanForecast(append(slices.Clone(bars), forming), a, forecastDefaultCtx())
	assertForecastReady(t, live)
	if live.ReferencePrice != 105 || live.ReferenceClosed || live.LastClosedPrice != 100 {
		t.Fatalf("unexpected live reference metadata: %+v", live)
	}
	if live.ATR != f.ATR || live.StructureAsOf != f.StructureAsOf || live.Regime != f.Regime {
		t.Fatalf("live bar polluted closed-only fields: live=%+v closed=%+v", live, f)
	}
	if live.Long.TriggerPrice == f.Long.TriggerPrice || !slices.Contains(live.NoticeCodes, "live-reference") {
		t.Fatalf("expected live trigger recalculation & notice: %+v", live)
	}
}

func TestChanForecastTimeframesAndCalmCopy(t *testing.T) {
	for _, longBias := range []int{70, 30} {
		for _, higherDir := range []int{1, -1, 0} {
			bars, a := forecastWithHigherFixture(longBias, higherDir)
			f := buildChanForecast(bars, a, forecastDefaultCtx())
			cur := "long"
			if longBias == 30 {
				cur = "short"
			}
			wantStatus := "countertrend"
			if higherDir == 0 {
				wantStatus = "mixed"
			} else if (higherDir > 0 && cur == "long") || (higherDir < 0 && cur == "short") {
				wantStatus = "aligned"
			}
			if f.Timeframe.Status != wantStatus || f.Timeframe.CurrentDirection != cur {
				t.Fatalf("timeframe status mismatch: got=%+v want=%s", f.Timeframe, wantStatus)
			}
			lang.Set("")
			zhTitle := chanForecastTitle(f, true)
			if !strings.Contains(zhTitle, "1小时") || !strings.Contains(zhTitle, "4小时") {
				t.Fatalf("unexpected zh title %q", zhTitle)
			}
			lang.Set("en")
			enTitle := chanForecastTitle(f, true)
			if !strings.Contains(enTitle, "1 hour") || !strings.Contains(enTitle, "4 hours") {
				t.Fatalf("unexpected en title %q", enTitle)
			}
			lang.Set("")
		}
	}
	t.Cleanup(func() { lang.Set("") })

	// Higher unavailable reasons + no higher timeframe on 1M.
	bars, a := forecastWithHigherFixture(70, 1)
	monthlyCtx := forecastDefaultCtx()
	monthlyCtx.Interval = "1M"
	monthly := buildChanForecast(bars, a, monthlyCtx)
	if monthly.Timeframe.Reason != "no-higher-timeframe" || monthly.Timeframe.HigherInterval != "" {
		t.Fatalf("1M should have no-higher-timeframe, got %+v", monthly.Timeframe)
	}
	if !strings.Contains(chanForecastSummary(monthly, true), "未提供更大周期") {
		t.Fatalf("unexpected 1M summary: %s", chanForecastSummary(monthly, true))
	}

	// Calm neutral copy in Chinese & English.
	vb, va := forecastWithHigherFixture(70, -1)
	va.Confluence.LongStatus = "opposed"
	vetoed := buildChanForecast(vb, va, forecastDefaultCtx())
	bb, ba := forecastWithHigherFixture(50, 1)
	balanced := buildChanForecast(bb, ba, forecastDefaultCtx())
	for _, f := range []chanForecast{vetoed, balanced} {
		lang.Set("")
		zh := chanForecastTitle(f, true) + " " + chanForecastSummary(f, true)
		if !strings.Contains(zh, "方向待明") || !strings.Contains(zh, "当前方向不明确") {
			t.Fatalf("expected calm zh copy, got %q", zh)
		}
		for _, bad := range []string{"做多", "做空", "偏多", "偏空", "逆势"} {
			if strings.Contains(zh, bad) {
				t.Fatalf("calm zh leaked %q in %q", bad, zh)
			}
		}
		lang.Set("en")
		en := chanForecastTitle(f, true) + " " + chanForecastSummary(f, true)
		for _, bad := range []string{"buy", "short after", "bullish", "bearish", "countertrend"} {
			if strings.Contains(strings.ToLower(en), bad) {
				t.Fatalf("calm en leaked %q in %q", bad, en)
			}
		}
	}
	lang.Set("")
}

func TestChanForecastVolatilityFallbackAndInvalidHistory(t *testing.T) {
	// Live price far from old structure falls back to local volatility references.
	bars, a := forecastStructuredFixture(70)
	far := forecastBar(50, 60, 59, 61)
	far.Open = true
	fFar := buildChanForecast(append(slices.Clone(bars), far), a, forecastDefaultCtx())
	assertForecastReady(t, fFar)
	if fFar.Mode != "volatility" || fFar.Direction != "neutral" || !slices.Contains(fFar.NoticeCodes, "volatility-reference") {
		t.Fatalf("expected volatility fallback, got %+v", fFar)
	}
	if !fFar.Long.Anchor.Estimated || fFar.Support.Price >= 60 || fFar.Resistance.Price <= 60 {
		t.Fatalf("unexpected local volatility anchors: %+v", fFar)
	}

	// Flat history with no Chan points exposes estimated references.
	flat := forecastFlatBars(50, 100)
	flatRaw := rawMarketBars(flat)
	flatA := chanForecastAnalysis{
		Bias:           chanBias{Long: 90, Samples: len(flat)},
		LastClosedTime: flatRaw[len(flatRaw)-1].T,
	}
	fFlat := buildChanForecast(flat, flatA, forecastDefaultCtx())
	assertForecastReady(t, fFlat)
	if fFlat.Mode != "volatility" || fFlat.Direction != "neutral" || !slices.Contains(fFlat.ReasonCodes, "structure-insufficient") {
		t.Fatalf("expected structure-insufficient volatility mode, got %+v", fFlat)
	}

	// Short history and invalid candles.
	for _, shortBars := range [][]chanForecastBar{
		nil,
		forecastFlatBars(13, 100),
		append(forecastFlatBars(13, 100), func() chanForecastBar { b := forecastBar(13, 100, 99, 101); b.Open = true; return b }()),
	} {
		f := buildChanForecast(shortBars, chanForecastAnalysis{}, forecastDefaultCtx())
		if f.Status != "insufficient" || f.Direction != "neutral" || f.Long.Status != "insufficient" || f.Short.Status != "insufficient" {
			t.Fatalf("short history must be insufficient: %+v", f)
		}
	}
	withBad := append(slices.Clone(flat),
		forecastBar(50, 100, 99, math.NaN()),
		forecastBar(51, 100, -1, 101),
	)
	fClean := buildChanForecast(withBad, flatA, forecastDefaultCtx())
	assertForecastReady(t, fClean)
	if fClean.ReferenceTime != flat[49].T || !slices.Contains(fClean.NoticeCodes, "invalid-candles-excluded") {
		t.Fatalf("expected invalid bars excluded cleanly: %+v", fClean)
	}
}

func TestChanForecastPriceScalesIntervalsAndMarkets(t *testing.T) {
	for _, price := range []float64{1e-7, 0.001, 1, 69000, 1e9} {
		for _, span := range []float64{0, 0.01, 100} {
			bars := make([]chanForecastBar, 50)
			lo := price
			if span > 0 {
				lo = price * 0.1
			}
			hi := price * (1 + span)
			for i := range 50 {
				bars[i] = forecastBar(i, price, lo, hi)
			}
			f := buildChanForecast(bars, chanForecastAnalysis{LastClosedTime: bars[49].T, Bias: chanBias{Long: 50, Samples: 50}}, forecastDefaultCtx())
			assertForecastReady(t, f)
			if f.Buffer < price*0.002-1e-18 || f.Buffer > price*0.08+1e-9 {
				t.Fatalf("buffer out of bounds at price=%v span=%v: buf=%v", price, span, f.Buffer)
			}
		}
	}

	ivs := []string{"1m", "5m", "15m", "30m", "1h", "4h", "1d", "1w", "1M"}
	mkts := []struct {
		mkt, sym string
	}{
		{"crypto", "BTCUSDT"},
		{"us", "US:AAPL"},
		{"hk", "HKEX:00700"},
		{"cn", "SSE:603993"},
	}
	for _, m := range mkts {
		for _, ivKey := range ivs {
			iv, ok := intervalOf(ivKey)
			if !ok {
				t.Fatalf("unknown interval %s", ivKey)
			}
			bars := make([]chanForecastBar, 50)
			for i := range 50 {
				tMs := forecastStartMs + int64(i)*iv.ms
				if ivKey == "1M" {
					tMs = time.Date(2020, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
				}
				bars[i] = chanForecastBar{Bar: market.Bar{T: tMs, O: 100, H: 101, L: 99, C: 100, V: 100}}
			}
			ctx := chanForecastContext{Market: m.mkt, Symbol: m.sym, Interval: ivKey}
			f := buildChanForecast(bars, chanForecastAnalysis{LastClosedTime: bars[49].T, Bias: chanBias{Long: 50, Samples: 50}}, ctx)
			assertForecastReady(t, f)
			if !strings.Contains(f.Long.ID, ":"+ivKey+":") {
				t.Fatalf("interval missing from id: %s", f.Long.ID)
			}
			if slices.Contains(f.NoticeCodes, "cn-short-restricted") != (m.mkt == "cn") {
				t.Fatalf("cn-short-restricted mismatch for %s: %v", m.mkt, f.NoticeCodes)
			}
		}
	}
}

func TestChanForecastCutoffReplayAndCenters(t *testing.T) {
	// Historical AsOf cutoff excludes future completed candles.
	bars := forecastFlatBars(70, 100)
	bars[60] = forecastBar(60, 1000, 999, 1001)
	ctx := forecastDefaultCtx()
	ctx.AsOf = bars[40].T + 3600_000
	fCutoff := buildChanForecast(bars, chanForecastAnalysis{LastClosedTime: bars[69].T, Bias: chanBias{Long: 70, Samples: 70}}, ctx)
	assertForecastReady(t, fCutoff)
	if fCutoff.ReferenceTime != bars[40].T || fCutoff.ReferencePrice != 100 || !slices.Contains(fCutoff.NoticeCodes, "future-candles-excluded") {
		t.Fatalf("cutoff failed: %+v", fCutoff)
	}

	// Replay prefix excludes later confirmations and provisional strokes.
	sb, sa := forecastStructuredFixture(70)
	expected := buildChanForecast(sb, sa, forecastDefaultCtx())
	saWithFuture := sa
	saWithFuture.Chart.Pivots = append(slices.Clone(sa.Chart.Pivots), chanPivot{Point: chanPoint{Index: 48, Price: 100.5}, Top: true, Known: 53})
	saWithFuture.Chart.Pens = append(slices.Clone(sa.Chart.Pens), chanLeg{From: chanPoint{Index: 45, Price: 99}, To: chanPoint{Index: 48, Price: 100.5}, Known: 49, Confirmed: false})
	gotReplay := buildChanForecast(sb, saWithFuture, forecastDefaultCtx())
	if gotReplay.Long.ID != expected.Long.ID || gotReplay.Support.Price != expected.Support.Price || gotReplay.Resistance.Price != expected.Resistance.Price {
		t.Fatalf("future/provisional structure leaked into forecast: got=%+v want=%+v", gotReplay, expected)
	}

	// Center boundaries require confirmed constituent segments & prefer latest boundary touch.
	cb := forecastFlatBars(220, 100)
	vertices := [][2]float64{{0, 96}, {10, 104}, {20, 98}, {80, 106}, {120, 98}, {160, 104}, {200, 99}}
	for _, v := range vertices {
		idx := int(v[0])
		cb[idx] = forecastBar(idx, 100, min(99, v[1]), max(101, v[1]))
	}
	var segs []chanLeg
	for i := 1; i < len(vertices); i++ {
		from := chanPoint{Index: int(vertices[i-1][0]), Price: vertices[i-1][1]}
		to := chanPoint{Index: int(vertices[i][0]), Price: vertices[i][1]}
		segs = append(segs, chanLeg{From: from, To: to, Known: to.Index + 2, Confirmed: true})
	}
	ca := chanForecastAnalysis{
		Chart: chanChart{
			Segments:     segs,
			SegmentZones: []chanZone{{First: 0, Last: 200, Low: 98, High: 104}},
		},
		Bias:           chanBias{Long: 70, Samples: 220},
		LastClosedTime: cb[219].T,
	}
	fCenter := buildChanForecast(cb, ca, forecastDefaultCtx())
	assertForecastReady(t, fCenter)
	if fCenter.Support.Source != "confirmed-center" || fCenter.Support.Index != 120 || fCenter.Resistance.Source != "confirmed-center" || fCenter.Resistance.Index != 160 {
		t.Fatalf("expected latest center boundary touches (120, 160), got sup=%+v res=%+v", fCenter.Support, fCenter.Resistance)
	}

	// Disconnected segment rejects center authentication.
	badCA := ca
	badCA.Chart.Segments = slices.Clone(segs)
	badCA.Chart.Segments[2].From = chanPoint{Index: 21, Price: 99}
	if fBad := buildChanForecast(cb, badCA, forecastDefaultCtx()); fBad.Mode != "volatility" {
		t.Fatalf("disconnected center should be rejected, got mode=%s", fBad.Mode)
	}

	// Completed bar availability preserves raw ReferenceTime while using StructureAsOf.
	if expected.ReferenceTime != sb[len(sb)-1].T || expected.StructureAsOf != expected.ReferenceTime+3600_000 || expected.AsOf != expected.StructureAsOf {
		t.Fatalf("unexpected completed availability times: %+v", expected)
	}
}

func TestChanForecastUIAndDecoupling(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.interval = "1m"
	a.bars = fakeBars(120, 60_000)
	ind := &a.indicators[0]
	s := a.seriesFor(ind)

	// Decoupling: mutating chanPlan state does not alter forecast.
	before := s.forecast
	s.planReady = true
	s.plans[0] = chanPlan{Long: true, EntryLow: 10, EntryHigh: 11, Trigger: 10, Stop: 5, Target1: 20, Target2: 25, Status: "triggered"}
	s.forecastKey = chanForecastCacheKey{}
	after := a.seriesFor(ind).forecast
	if after.Direction != before.Direction || after.Long.ID != before.Long.ID || after.Short.ID != before.Short.ID {
		t.Fatal("forecast depended on frozen chanPlan state")
	}

	// Neutral forecast hides directional setup buttons in forecast mode, shows calm title.
	clear(a.forecastStore.entries)
	s.forecastPreferred = ""
	a.chanForecastPick = 0
	s.forecastDraft.Direction = "neutral"
	tt := newTester(a, true)
	openChanPriceDock(t, tt, a, "价位")
	if _, ok := tt.Find("预判"); !ok {
		t.Fatal("forecast mode button missing")
	}
	if _, ok := tt.Find("计划"); !ok {
		t.Fatal("plan mode button missing")
	}
	if _, ok := tt.Find("做多"); ok {
		t.Fatal("neutral forecast should not display directional toggle")
	}
	if !tt.HasText(lang.T("后续走势预判")) || !tt.HasText(lang.T("方向待明")) {
		t.Fatal("neutral forecast panel/callout labels missing")
	}

	// Directional forecast shows Long/Short toggles & switches side cleanly.
	s.forecastDraft.Direction = "long"
	s.forecastDraft.Timeframe = chanTimeframeAssessment{
		Status:           "aligned",
		CurrentDirection: "long",
		HigherDirection:  "long",
		HigherInterval:   "5m",
		Reason:           "ready",
	}
	a.refreshAnalysisUI()
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("做多"); !ok {
		t.Fatal("directional forecast missing long toggle")
	}
	if _, ok := tt.Find("做空"); !ok {
		t.Fatal("directional forecast missing short toggle")
	}
	slowAnalysisClick(tt, a, chanButtonPoint(t, tt, "做空", true))
	if a.chanForecastPick != -1 || !a.chanShort {
		t.Fatalf("clicking short toggle did not update forecast selection: pick=%d short=%v", a.chanForecastPick, a.chanShort)
	}
	if !tt.HasText("做空方案 · " + chanForecastKindText(s.forecast.Short) + " · 备选") {
		t.Fatalf("expected alternative short setup label, texts=%v", tt.Texts())
	}

	// English mode across directional CN forecast & higher timeframe renders zero Han characters.
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	s.forecastSnapshot.Forecast.Context.Market = "cn"
	a.refreshAnalysisUI()
	tt.Frame()
	tt.Frame()
	for _, txt := range tt.Texts() {
		if han(txt) {
			t.Fatalf("Han character leaked into English forecast UI: %q", txt)
		}
	}

	// Stale/disconnected feed pauses forecast and hides directional buttons.
	lang.Set("")
	a.err = "offline"
	a.refreshAnalysisUI()
	tt.Frame()
	tt.Frame()
	if !tt.HasText(lang.T("数据待更新 · 暂不提供新预判")) {
		t.Fatal("stale forecast warning missing")
	}
	if _, ok := tt.Find("做多"); ok {
		t.Fatal("stale forecast should hide directional toggles")
	}

	// Switching between forecast and plan modes via clicks works cleanly.
	a.err = ""
	tt.Frame()
	tt.Frame()
	click(t, tt, "计划")
	if !a.chanShowPlan {
		t.Fatal("clicking plan mode button did not switch to plan mode")
	}
	click(t, tt, "预判")
	if a.chanShowPlan {
		t.Fatal("clicking forecast mode button did not switch back to forecast mode")
	}
}

func TestChanCalloutsToggle(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.interval = "1m"
	a.bars = fakeBars(120, 60_000)
	a.set.Chart.WatchDetail = false
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	s.forecast.Status = "ready"
	s.forecast.Direction = "long"
	s.forecast.Long.Status = "ready"
	s.forecast.Long.ZoneLow = 79500
	s.forecast.Long.ZoneHigh = 80500
	s.forecast.Long.TriggerPrice = 80000
	s.forecast.Long.InvalidationPrice = 10
	s.forecast.Long.Targets[0].Price = 150000
	s.forecast.Long.Targets[1].Price = 200000
	// The renderer projects the stored snapshot on each frame.
	s.forecast.Long.Side = "long"
	s.forecast.Long.TriggerRule = "close-above"
	s.forecast.Context.Symbol, s.forecast.Context.Interval = a.symbol, a.interval
	bars, _ := splitChanBars(a.bars, a.interval, time.Now().UnixMilli()+a.clock, false)
	snap, ok := newChanForecastSnapshot(s.forecast, "long", bars, ind.Params[0] != 0, a.rth(), time.Now().UnixMilli(), chanForecastSnapshot{})
	if !ok {
		t.Fatal("could not create test snapshot")
	}
	a.forecastStore.load(a.chanForecastSnapshotPath())
	key := chanForecastSnapshotKey(a.symbol, a.interval, ind.Params[0] != 0, a.rth(), "long")
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	a.chanForecastPick, a.chanForecastGen = 1, a.gen

	lo, hi := a.overlayRange(0, len(a.bars)-1, 79000, 81000, false)
	if lo != 10 || hi != 200000 {
		t.Fatalf("expected callouts to widen range, got [%v, %v]", lo, hi)
	}

	for _, status := range []string{"invalidated", "target"} {
		ended := snap
		reason := "stop"
		if status == "target" {
			reason = "target"
		}
		ended.end(reason, bars[len(bars)-1], status)
		if err := a.forecastStore.put(key, ended); err != nil {
			t.Fatal(err)
		}
		lo, hi = a.overlayRange(0, len(a.bars)-1, 79000, 81000, false)
		if lo != 79000 || hi != 81000 || a.chanCalloutsActive(len(a.bars)-1) {
			t.Fatalf("%s forecast still affects chart range/layout: [%v, %v]", status, lo, hi)
		}
		if got := a.forecastStore.entries[key]; got.Status != status || got.Forecast.Long.InvalidationPrice != snap.Forecast.Long.InvalidationPrice {
			t.Fatalf("%s forecast history was changed: %+v", status, got)
		}
	}
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	if !a.chanCalloutsActive(len(a.bars) - 1) {
		t.Fatal("renewed waiting forecast did not restore chart annotations")
	}

	tt := newTester(a, true)
	tt.Frame()
	if _, ok := tt.Find("价位"); !ok {
		t.Fatal("callouts toggle missing")
	}
	if _, ok := tt.Find("做多"); !ok {
		t.Fatal("directional button missing before toggle off")
	}

	click(t, tt, "价位")
	if a.set.ChanPricePane {
		t.Fatal("disabling callouts must also close the dock")
	}
	if ind.Params[7] != 0 {
		t.Fatalf("expected callouts param off, got %v", ind.Params)
	}
	if saved := loadSettings(a.file).Charts[0].Indicators[0].Params; len(saved) <= 7 || saved[7] != 0 {
		t.Fatalf("expected callouts param persisted off, got %v", saved)
	}
	if _, ok := tt.Find("预判"); ok {
		t.Fatal("expected mode pill hidden when callouts are off")
	}
	if _, ok := tt.Find("做多"); ok {
		t.Fatal("expected directional pill hidden when callouts are off")
	}
	if _, ok := tt.Find("价位"); !ok {
		t.Fatal("expected callouts toggle pill to remain visible")
	}
	lo, hi = a.overlayRange(0, len(a.bars)-1, 79000, 81000, false)
	if lo != 79000 || hi != 81000 {
		t.Fatalf("expected hidden callouts not to widen range, got [%v, %v]", lo, hi)
	}

	click(t, tt, "价位")
	if !a.set.ChanPricePane {
		t.Fatal("enabling callouts must also open the dock")
	}
	// Check chart-only controls without duplicate panel labels.
	click(t, tt, "关闭缠论价位面板")
	if ind.Params[7] != 1 {
		t.Fatalf("expected callouts param on, got %v", ind.Params)
	}
	if _, ok := tt.Find("预判"); !ok {
		t.Fatal("expected mode pill restored when callouts are on")
	}
	if _, ok := tt.Find("做多"); !ok {
		t.Fatal("expected directional pill restored when callouts are on")
	}

	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	a.publishUI()
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("Levels"); !ok {
		t.Fatal("expected English callouts toggle label")
	}
	for _, txt := range tt.Texts() {
		if han(txt) {
			t.Fatalf("Han character leaked into English chart toggle: %q", txt)
		}
	}
}
