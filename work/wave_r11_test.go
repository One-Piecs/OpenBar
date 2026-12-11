package main

import (
	"path/filepath"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

func TestWaveR11CaseSensitiveChartWaveDegree(t *testing.T) {
	cases := map[string]wave.Degree{
		"3M":      wave.Degree3M,
		"1M":      wave.Degree1M,
		"1w":      wave.Degree1W,
		"1d":      wave.Degree1D,
		"4h":      wave.Degree4H,
		"1h":      wave.Degree1H,
		"30m":     wave.Degree30m,
		"15m":     wave.Degree15m,
		"5m":      wave.Degree5m,
		"1m":      wave.Degree1m,
		"3m":      "",
		"unknown": "",
		"":        "",
	}
	for iv, want := range cases {
		if got := chartWaveDegree(iv); got != want {
			t.Fatalf("chartWaveDegree(%q) = %q, want %q", iv, got, want)
		}
	}
}

func TestWaveR11SubHourFailClosedAndExperimentalCompleteness(t *testing.T) {
	bars := fakeBars(100, 15*60_000)
	now := time.UnixMilli(bars[len(bars)-1].T).Add(time.Hour)
	cfgOff := wave.DefaultConfig()
	if _, ok := waveLocalFallback(bars, "BTCUSDT", "15m", "", "", cfgOff, now, now); ok {
		t.Fatal("15m fallback succeeded even though EnableIntradayExt=false")
	}

	// With EnableIntradayExt=true, Analyze fills complete paths, marks, constraints, Fib & scenarios on 15m.
	cfgOn := wave.DefaultConfig()
	cfgOn.EnableIntradayExt = true
	cfgOn.ScaleMode = wave.ScaleLog
	cfgOn.Degrees = append(wave.StandardDegrees, wave.Degree15m)
	daily := fakeBars(60, 86_400_000)
	rawDaily := marketBarsToWaveRawForSession(daily, 86_400_000, "test", "24/7", "", "1d")
	raw15m := marketBarsToWaveRawForSession(bars, 15*60_000, "test", "24/7", "", "15m")
	obs := time.UnixMilli(raw15m[len(raw15m)-1].CloseTime).Add(time.Minute)
	res, err := wave.Analyze(wave.AnalysisInput{
		Symbol:     "BTCUSDT",
		Calendar:   "24/7",
		ObservedAt: obs,
		AsOf:       obs,
		Daily:      rawDaily,
		IntradayExt: map[wave.Degree][]wave.RawBar{
			wave.Degree15m: raw15m,
		},
	}, cfgOn)
	if err != nil {
		t.Fatal(err)
	}
	row := res.Levels[wave.Degree15m]
	if row == nil || len(row.ConfirmedPath) == 0 || row.Fibonacci == nil || len(row.Scenarios) != 3 {
		t.Fatalf("incomplete experimental 15m LevelResult: %+v", row)
	}
}

func TestWaveR11LocalFallbackRespectsScaleAndBreaches(t *testing.T) {
	bars := fakeBars(80, 3_600_000)
	// Multiply recent highs/closes to span > 10x for ScaleAuto -> ScaleLog.
	for i := 45; i < len(bars); i++ {
		bars[i].O *= 15
		bars[i].H *= 15
		bars[i].L *= 15
		bars[i].C *= 15
	}
	now := time.UnixMilli(bars[len(bars)-1].T).Add(2 * time.Hour)
	cfg := wave.DefaultConfig()
	cfg.ScaleMode = wave.ScaleAuto
	res, ok := waveLocalFallback(bars, "BTCUSDT", "1h", "", "", cfg, now, now)
	if !ok || res.ScaleUsed != wave.ScaleLog || res.PriceSpanRatio < wave.AutoLogPriceRatio {
		t.Fatalf("local fallback ignored ScaleAuto -> ScaleLog: ok=%t scale=%s ratio=%v", ok, res.ScaleUsed, res.PriceSpanRatio)
	}
}

func TestWaveR11ParentInvalidatedPropagation(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	rawDaily := marketBarsToWaveRawForSession(bars, 86_400_000, "test", "XNYS", "", "1d")
	obs := time.UnixMilli(rawDaily[len(rawDaily)-1].CloseTime).Add(time.Minute)
	cfg := wave.DefaultConfig()
	base, err := wave.Analyze(wave.AnalysisInput{
		Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: rawDaily,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Verify child never inherits an invalidated/conflict parent anywhere in Levels.
	for i := 1; i < len(base.Order); i++ {
		parent := base.Levels[base.Order[i-1]]
		child := base.Levels[base.Order[i]]
		if parent != nil && (parent.Status == "invalidated" || parent.Status == "conflict" || parent.Status == "blocked") {
			if child != nil && (child.Active != nil || child.Status == "active") {
				t.Fatalf("child level %s remained active under %s parent %s", child.Level, parent.Status, parent.Level)
			}
		}
	}
	// Explicitly invalidate 1W and ensure 1D blocks if 1W is invalidated.
	wRow := base.Levels[wave.Degree1W]
	if wRow != nil && wRow.Active != nil {
		invPrice := wRow.Active.Invalidation.Price
		last := &rawDaily[len(rawDaily)-1]
		if wRow.Active.Invalidation.Breach == "below" {
			last.Low = invPrice * 0.5
			last.Close = invPrice * 0.6
		} else {
			last.High = invPrice * 1.5
			last.Close = invPrice * 1.4
		}
		after, err := wave.Analyze(wave.AnalysisInput{
			Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: rawDaily,
		}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if wAfter := after.Levels[wave.Degree1W]; wAfter != nil && wAfter.Status == "invalidated" {
			if dAfter := after.Levels[wave.Degree1D]; dAfter == nil || dAfter.Status != "blocked" || dAfter.Active != nil {
				t.Fatalf("1D child did not block under invalidated 1W parent: %+v", dAfter)
			}
		}
	}
}

func TestWaveR11SnapshotConfirmedOnlyResAsOfAmbiguousAndSuperseded(t *testing.T) {
	bars := fakeBars(60, 3_600_000)
	provRes := wave.AnalysisResult{
		Symbol:           "BTCUSDT",
		AlgorithmVersion: wave.AlgorithmVersion,
		ConfigHash:       wave.DefaultConfig().Hash(),
		AsOfMs:           bars[len(bars)-1].T + 3_600_000,
		DataProvenance:   "live_observed",
	}
	provRow := &wave.LevelResult{
		Level:  wave.Degree1H,
		Status: "provisional",
		Active: &wave.ActiveWave{Level: wave.Degree1H, Label: "1", Direction: 1, Invalidation: wave.Boundary{Price: 90, Breach: "below"}},
	}
	if _, ok := newWaveSnapshot(provRes, provRow, "1h", "crypto", "", "", "full", bars, provRes.AsOfMs); ok {
		t.Fatal("provisional setup must NOT create an active frozen snapshot")
	}

	// Same-bar defense + target hit marks Ambiguous=true and invalidated.
	activeRow := &wave.LevelResult{
		Level:  wave.Degree1H,
		Status: "active",
		Active: &wave.ActiveWave{Level: wave.Degree1H, Label: "3", Direction: 1, Invalidation: wave.Boundary{Price: 95, Breach: "below"}},
		Scenarios: []wave.Scenario{
			{Visible: true, Route: "follow", Targets: &[2]float64{120, 140}},
		},
	}
	snap, ok := newWaveSnapshot(provRes, activeRow, "1h", "crypto", "", "", "local", bars, provRes.AsOfMs)
	if !ok || snap.DataProvenance != "live_observed" || snap.AsOf != provRes.AsOfMs {
		t.Fatalf("unexpected created snapshot: ok=%t snap=%+v", ok, snap)
	}
	nextBar := market.Bar{T: bars[len(bars)-1].T + 3_600_000, O: 100, H: 125, L: 90, C: 110, V: 50}
	snap.advance(nextBar, nextBar.T+3_600_000)
	if !snap.Ambiguous || snap.Status != "invalidated" || snap.EndReason != "defense-target-same-bar" {
		t.Fatalf("same-bar breach+target did not mark Ambiguous: %+v", snap)
	}

	// Async store write completes before subsequent load(path) barrier.
	dir := t.TempDir()
	path := filepath.Join(dir, "wave_snapshots.json")
	storeA := waveSnapshotStore{loaded: true, path: path}
	activeSnap, _ := newWaveSnapshot(provRes, activeRow, "1h", "crypto", "", "", "local", bars, provRes.AsOfMs)
	storeA.putAsync("k1", activeSnap, nil, nil)
	storeB := waveSnapshotStore{}
	storeB.load(path)
	if got, exists := storeB.entries["k1"]; !exists || got.AsOf != provRes.AsOfMs {
		t.Fatalf("async snapshot write missing after load barrier: exists=%t got=%+v", exists, got)
	}

	// Superseded local snapshot is archived once when Full arrives with no active setup.
	supEntries := map[string]waveSnapshot{"k1": activeSnap}
	supHist := map[string][]waveSnapshot{}
	noActiveRow := &wave.LevelResult{Level: wave.Degree1H, Status: "complete"}
	syncSnapshotBook("k1", provRes, noActiveRow, "crypto", "1h", "", "", "full", bars, 3_600_000, provRes.AsOfMs+3_600_000, supEntries, supHist, nil)
	if _, stillActive := supEntries["k1"]; stillActive {
		t.Fatal("stale local snapshot should be deleted when superseded by inactive Full result")
	}
	if len(supHist["k1"]) != 1 || supHist["k1"][0].Status != "superseded" || supHist["k1"][0].EndReason != "full-mtf-ready" {
		t.Fatalf("expected exactly 1 superseded archive entry, got %+v", supHist["k1"])
	}
}

func TestWaveR11ConfluenceValidationAndPaintCache(t *testing.T) {
	bars := makeConfluenceBars(50, true)
	ch := makeSyntheticChanSeries(1, 80, 1, 1, 1, 1, 105, 115)
	bullFib := &wave.FibRuler{Direction: 1, Position: wave.FibPosition{State: "above"}, AvailableSince: "2025-02-10"}

	// Symbol mismatch ignored fail-closed.
	wrongSym := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
	wrongSym.Symbol = "OTHER"
	resWrong := evaluateChanWaveConfluence(bars, "US:AAPL", "1d", ch, &wrongSym, wave.Degree1D, nil)
	if resWrong.Status == "ready" || resWrong.WaveDirection != 0 {
		t.Fatalf("wrong-symbol wave result leaked into confluence: %+v", resWrong)
	}

	// Stale AsOfMs strictly older than last closed bar open ignored fail-closed.
	staleWave := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
	staleWave.Symbol = "US:AAPL"
	staleWave.AsOfMs = bars[len(bars)-1].T - 1
	resStale := evaluateChanWaveConfluence(bars, "US:AAPL", "1d", ch, &staleWave, wave.Degree1D, nil)
	if resStale.Status == "ready" || resStale.WaveDirection != 0 {
		t.Fatalf("stale-AsOf wave result leaked into confluence: %+v", resStale)
	}

	// Unconfirmed observed_parent Fib is excluded from wave_fib evidence.
	obsFib := &wave.FibRuler{Direction: 1, Source: "observed_parent", Confirmed: false, Position: wave.FibPosition{State: "above"}}
	curWave := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, obsFib)
	curWave.Symbol = "US:AAPL"
	curWave.AsOfMs = bars[len(bars)-1].T + 86_400_000
	resObs := evaluateChanWaveConfluence(bars, "US:AAPL", "1d", ch, &curWave, wave.Degree1D, nil)
	for _, ev := range resObs.Evidence {
		if ev.ID == "wave_fib" && ev.Available {
			t.Fatalf("unconfirmed observed_parent Fib contributed directional confluence: %+v", ev)
		}
	}

	// Paint-frame confluence cache populates on first draw and reuses without recomputing on second frame.
	a := withIndicators(forkChanKind, "wave")
	a.set.Chart.WatchDetailH = 1200
	a.set.WavePane = true
	tt := newTester(a, true)
	tt.Frame()
	waveInd := a.findIndicatorByKind("wave")
	if waveInd == nil {
		t.Fatal("missing wave indicator")
	}
	ws := a.seriesFor(waveInd)
	if ws == nil || ws.wave == nil || !ws.wave.hasConfluenceRes || ws.wave.confluenceKey == "" {
		t.Fatalf("paint-frame confluence cache was not populated: %+v", ws)
	}
	firstKey := ws.wave.confluenceKey
	ws.wave.confluenceRes.Status = "sentinel-cached"
	tt.Frame()
	if ws.wave.confluenceKey != firstKey || ws.wave.confluenceRes.Status != "sentinel-cached" {
		t.Fatalf("second frame recomputed confluence despite unchanged key: key=%q status=%q", ws.wave.confluenceKey, ws.wave.confluenceRes.Status)
	}
	// Changing wave AsOfMs invalidates cwKey and recomputes fresh result.
	ws.wave.result.AsOfMs++
	ws.wave.localResult.AsOfMs++
	a.refreshAnalysisUI()
	a.cell.repaintData()
	tt.Frame()
	if ws.wave.confluenceKey == firstKey || ws.wave.confluenceRes.Status == "sentinel-cached" {
		t.Fatalf("confluence cache failed to invalidate on AsOfMs change: key=%q status=%q", ws.wave.confluenceKey, ws.wave.confluenceRes.Status)
	}
}
