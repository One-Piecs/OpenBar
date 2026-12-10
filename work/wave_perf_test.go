package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

func TestWavePerfMultiChartConcurrentFetch(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &waveCountingFeed{
		bars:  fakeBars(260, 3_600_000),
		delay: 15 * time.Millisecond,
	}
	now := time.Now()
	keys := []waveBarKey{
		{Symbol: "BTCUSDT", Interval: "1d", Session: "default", Adjustment: "none"},
		{Symbol: "BTCUSDT", Interval: "1h", Session: "default", Adjustment: "none"},
	}

	var wg sync.WaitGroup
	for g := range 24 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := keys[id%len(keys)]
			ent := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 1000, 3_600_000, time.Minute, now)
			if ent.err != "" || len(ent.bars) != 260 {
				t.Errorf("goroutine %d unexpected result: err=%q len=%d", id, ent.err, len(ent.bars))
			}
		}(g)
	}
	wg.Wait()

	if calls := feed.calls.Load(); calls != 2 {
		t.Fatalf("expected exactly 2 upstream singleflight calls (1 per key), got %d", calls)
	}
}

func TestWavePerfRapidSwitchCancellation(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &waveCountingFeed{
		bars:  fakeBars(120, 86_400_000),
		delay: 80 * time.Millisecond,
	}
	now := time.Now()

	var cancelledErrs atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			defer cancel()
			k := waveBarKey{Symbol: fmt.Sprintf("SYM%d", idx), Interval: "1d", Session: "rth"}
			ent := mgr.fetchBarsWithDedupe(ctx, feed, k, 0, 500, 86_400_000, time.Minute, now)
			if ent.err != "" {
				cancelledErrs.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if cancelledErrs.Load() == 0 {
		t.Fatal("expected cancelled waits to report context error cleanly")
	}

	// Simulate rapid replay generation switching discarding stale callbacks cleanly.
	a := withIndicators("wave")
	cell := a.cells[0]
	oldGen := cell.analysisReplayGen
	a.resetAnalysisReplayState()
	if cell.analysisReplayGen <= oldGen {
		t.Fatalf("expected analysisReplayGen to increment on reset (%d -> %d)", oldGen, cell.analysisReplayGen)
	}
}

func TestWavePerfDataRevisionAndSymbolInvalidation(t *testing.T) {
	mgr := newWaveDataManager()
	barsA := marketBarsToWaveRaw(fakeBars(100, 86_400_000), 86_400_000, "test")
	barsB := append([]wave.RawBar(nil), barsA...)
	barsB[len(barsB)-1].Close *= 1.05

	revA := wave.ComputeDataRevision(barsA, nil)
	revB := wave.ComputeDataRevision(barsB, nil)
	if revA == revB {
		t.Fatal("expected ComputeDataRevision to change when bar Close revises")
	}

	kA := waveAnalysisKey{Symbol: "US:AAPL", Interval: "1d", AlgoVer: wave.AlgorithmVersion, ConfigHash: "cfg", DataRev: revA}
	kB := waveAnalysisKey{Symbol: "US:AAPL", Interval: "1d", AlgoVer: wave.AlgorithmVersion, ConfigHash: "cfg", DataRev: revB}
	kOther := waveAnalysisKey{Symbol: "US:MSFT", Interval: "1d", AlgoVer: wave.AlgorithmVersion, ConfigHash: "cfg", DataRev: revA}

	mgr.putCachedAnalysis(kA, wave.AnalysisResult{Symbol: "US:AAPL", HighestLevel: wave.Degree1D})
	mgr.putCachedAnalysis(kOther, wave.AnalysisResult{Symbol: "US:MSFT", HighestLevel: wave.Degree1D})

	if _, ok := mgr.getCachedAnalysis(kB); ok {
		t.Fatal("revised DataRev unexpectedly hit stale analysis cache")
	}
	mgr.invalidateSymbol("US:AAPL")
	if _, ok := mgr.getCachedAnalysis(kA); ok {
		t.Fatal("expected invalidateSymbol to purge US:AAPL cache")
	}
	if _, ok := mgr.getCachedAnalysis(kOther); !ok {
		t.Fatal("invalidateSymbol must not purge unrelated symbol US:MSFT")
	}
}

func TestWavePerfNetworkFailureAndRecovery(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &waveCountingFeed{err: errors.New("upstream 503")}
	key := waveBarKey{Symbol: "US:NVDA", Interval: "1d", Session: "eth"}
	now := time.Now()

	ent1 := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 500, 86_400_000, 30*time.Second, now)
	if ent1.err == "" {
		t.Fatal("expected transient network error")
	}
	mgr.mu.Lock()
	cachedLen := mgr.barsLRU.len()
	mgr.mu.Unlock()
	if cachedLen != 0 {
		t.Fatalf("failed fetch must not poison barsLRU, len=%d", cachedLen)
	}

	// Recover on retry once upstream becomes healthy again.
	feed.err = nil
	feed.bars = fakeBars(90, 86_400_000)
	ent2 := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 500, 86_400_000, 30*time.Second, now.Add(time.Minute))
	if ent2.err != "" || len(ent2.bars) != 90 {
		t.Fatalf("expected clean recovery after upstream heals, got err=%q len=%d", ent2.err, len(ent2.bars))
	}
}

func TestWavePerfBoundedLRUUnderLoad(t *testing.T) {
	mgr := newWaveDataManager()
	bars := marketBarsToWaveRaw(fakeBars(20, 86_400_000), 86_400_000, "bench")
	now := time.Now()

	for i := range 300 {
		sym := fmt.Sprintf("SYM%03d", i)
		mgr.mu.Lock()
		mgr.barsLRU.put(waveBarKey{Symbol: sym, Interval: "1d"}, waveBarEntry{bars: bars, observedAt: now})
		mgr.mu.Unlock()
		mgr.putCachedAnalysis(waveAnalysisKey{Symbol: sym, Interval: "1d", DataRev: "r1"}, wave.AnalysisResult{Symbol: sym})
	}

	mgr.mu.Lock()
	barsN := mgr.barsLRU.len()
	analysisN := mgr.analysisLRU.len()
	mgr.mu.Unlock()

	if barsN > 64 {
		t.Fatalf("barsLRU exceeded cap 64: %d", barsN)
	}
	if analysisN > 128 {
		t.Fatalf("analysisLRU exceeded cap 128: %d", analysisN)
	}
}

func BenchmarkWaveHighFreqTickUpdate(b *testing.B) {
	mgr := newWaveDataManager()
	defer mgr.close()
	bars := fakeBars(240, 3_600_000)
	baseRaw := marketBarsToWaveRaw(bars, 3_600_000, "tick")
	rev := wave.ComputeDataRevision(baseRaw, nil)
	k := waveAnalysisKey{Symbol: "BTCUSDT", Interval: "1h", AlgoVer: wave.AlgorithmVersion, ConfigHash: "std", DataRev: rev}
	mgr.putCachedAnalysis(k, wave.AnalysisResult{Symbol: "BTCUSDT", HighestLevel: wave.Degree1H})

	b.ReportAllocs()
	var i int
	for b.Loop() {
		if i%16 == 0 {
			// Every 16th tick updates bar revision cleanly; other 15 ticks hit L1 analysis cache.
			mod := append([]wave.RawBar(nil), baseRaw...)
			mod[len(mod)-1].Close += float64(i%7) * 0.1
			_ = wave.ComputeDataRevision(mod, nil)
		}
		_, _ = mgr.getCachedAnalysis(k)
		i++
	}
}

func BenchmarkWaveMultiChartLayout(b *testing.B) {
	for _, charts := range []int{1, 4, 8} {
		b.Run(fmt.Sprintf("%d_charts", charts), func(b *testing.B) {
			mgr := newWaveDataManager()
			defer mgr.close()
			feed := &waveCountingFeed{bars: fakeBars(260, 86_400_000)}
			syms := make([]string, charts)
			for i := range charts {
				// Half of multi-pane setups share the same ticker on different layouts/intervals.
				syms[i] = fmt.Sprintf("SYM%d", i%max(1, charts/2))
			}
			now := time.Now()
			var hits, total int
			b.ReportAllocs()
			for b.Loop() {
				for _, sym := range syms {
					key := waveBarKey{Symbol: sym, Interval: "1d", Session: "default", Adjustment: "none"}
					ent := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 500, 86_400_000, time.Hour, now)
					if ent.err == "" {
						hits++
					}
					total++
				}
			}
			b.ReportMetric(float64(feed.calls.Load())/float64(max(1, b.N)), "upstream/op")
			b.ReportMetric(100.0*float64(total-int(feed.calls.Load()))/float64(max(1, total)), "hit_pct")
		})
	}
}

func BenchmarkWaveCacheStress10K(b *testing.B) {
	lru := newWeightedWaveLRU[string, waveBarEntry](512, 16*1024*1024, func(e waveBarEntry) int64 {
		return int64(len(e.bars)*112) + 128
	})
	bars := marketBarsToWaveRaw(fakeBars(60, 86_400_000), 86_400_000, "bench")
	keys := make([]string, 10_000)
	for i := range keys {
		keys[i] = fmt.Sprintf("SYM%05d|1d|rth|split", i)
	}
	b.ReportAllocs()
	var idx int
	for b.Loop() {
		k := keys[idx%len(keys)]
		if _, ok := lru.get(k); !ok {
			lru.put(k, waveBarEntry{bars: bars})
		}
		idx++
	}
}

func BenchmarkWaveRapidSwitch(b *testing.B) {
	presets := []wave.Preset{wave.PresetStandard, wave.PresetFine, wave.PresetMacro}
	bars := fakeBars(220, 3_600_000)
	now := time.UnixMilli(bars[len(bars)-1].T).Add(2 * time.Hour)
	var staleDropped, step int
	b.ReportAllocs()
	for b.Loop() {
		cfg := wave.ConfigForPreset(presets[step%len(presets)])
		a := testApp()
		s := &series{wave: &waveSeriesState{latestRequestID: uint64(step + 2)}}
		req := waveAnalysisRequest{
			RequestID:       uint64(step + 1), // intentionally superseded by latestRequestID
			ChartGeneration: a.gen,
			Symbol:          "BTCUSDT",
			Interval:        "1h",
		}
		res, ok := waveLocalFallback(bars, "BTCUSDT", "1h", "", "", cfg, now, now)
		if !ok {
			b.Fatal("expected fallback result")
		}
		if !a.acceptWaveAnalysisResult(s, req, waveAnalysisKey{}, &res, nil, now) {
			staleDropped++
		}
		a.close()
		step++
	}
	b.ReportMetric(float64(staleDropped)/float64(max(1, b.N)), "stale_drops/op")
}

func BenchmarkWaveConfluenceColdVsCached(b *testing.B) {
	bars := makeConfluenceBars(120, true)
	ch := makeSyntheticChanSeries(1, 80, 1, 1, 1, 1, 105, 115)
	bullFib := &wave.FibRuler{Direction: 1, Position: wave.FibPosition{State: "above"}, AvailableSince: "2025-02-10"}
	w := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
	w.Symbol = "US:AAPL"
	w.AsOfMs = bars[len(bars)-1].T + 86_400_000

	b.Run("Cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got := evaluateChanWaveConfluence(bars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
			if got.Status != "ready" {
				b.Fatalf("unexpected status %q", got.Status)
			}
		}
	})
	b.Run("CachedKeyCheck", func(b *testing.B) {
		cached := evaluateChanWaveConfluence(bars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		s := &series{wave: &waveSeriesState{
			hasConfluenceRes: true,
			confluenceKey:    "US:AAPL|1d|120",
			confluenceRes:    cached,
		}}
		b.ReportAllocs()
		for b.Loop() {
			if !s.wave.hasConfluenceRes || s.wave.confluenceKey == "" || s.wave.confluenceRes.Status != "ready" {
				b.Fatal("cache miss")
			}
		}
	})
}

func TestWavePerfMetricsReport(t *testing.T) {
	cfg := wave.DefaultConfig()
	bars := makeClosedMarketBars(260, 86_400_000, 0)
	obs := time.UnixMilli(bars[len(bars)-1].T).Add(25 * time.Hour)

	runtime.GC()
	var mBefore, mAfter runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	durs := make([]time.Duration, 0, 80)
	for i := range 80 {
		b := bars[:180+i]
		t0 := time.Now()
		res, ok := waveLocalFallback(b, "BTCUSDT", "1d", "", "", cfg, obs, obs)
		durs = append(durs, time.Since(t0))
		if !ok || res.Chain == "" {
			t.Fatalf("step %d failed fallback", i)
		}
	}
	slices.Sort(durs)
	p50 := durs[len(durs)*50/100]
	p95 := durs[len(durs)*95/100]
	p99 := durs[len(durs)*99/100]

	// 10k LRU memory check & GC stats.
	mgr := newWaveDataManager()
	defer mgr.close()
	sampleBars := marketBarsToWaveRaw(bars[:60], 86_400_000, "mem")
	for i := range 10_000 {
		mgr.putCachedAnalysis(waveAnalysisKey{
			Symbol: fmt.Sprintf("SYM%05d", i), Interval: "1d", DataRev: "r1",
		}, wave.AnalysisResult{Symbol: "SYM"})
		mgr.mu.Lock()
		mgr.barsLRU.put(waveBarKey{Symbol: fmt.Sprintf("SYM%05d", i), Interval: "1d"}, waveBarEntry{bars: sampleBars, observedAt: obs})
		mgr.mu.Unlock()
	}
	runtime.GC()
	runtime.ReadMemStats(&mAfter)

	// Measure stale drop & cancel rate on concurrent singleflight + scheduler.
	feed := &waveCountingFeed{bars: bars, delay: 20 * time.Millisecond}
	var cancelled atomic.Int32
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ctx := context.Background()
			var cancel context.CancelFunc
			if id < 6 {
				ctx, cancel = context.WithTimeout(ctx, 2*time.Millisecond)
			} else {
				cancel = func() {}
			}
			defer cancel()
			ent := mgr.fetchBarsWithDedupe(ctx, feed, waveBarKey{Symbol: "RACE", Interval: "1d"}, 0, 300, 86_400_000, time.Minute, obs)
			if ent.err != "" {
				cancelled.Add(1)
			}
		}(i)
	}
	wg.Wait()

	// Replay cache isolation hit rate on repeated 8-pane reads.
	var hitCount, reqCount int
	for pass := range 10 {
		_ = pass
		for pane := range 8 {
			reqCount++
			k := waveBarKey{Symbol: fmt.Sprintf("PANE%d", pane%4), Interval: "1d"}
			ent := mgr.fetchBarsWithDedupe(context.Background(), feed, k, 0, 300, 86_400_000, time.Hour, obs)
			if ent.err == "" {
				hitCount++
			}
		}
	}
	var _ = market.Bar{}
	t.Logf("PERF_METRICS p50=%v p95=%v p99=%v peak_sys_mib=%.2f heap_inuse_mib=%.2f gc_cycles=%d cancelled=%d/12 upstream_calls=%d pane_reads=%d/%d",
		p50, p95, p99,
		float64(mAfter.Sys)/(1024*1024),
		float64(mAfter.HeapInuse)/(1024*1024),
		int64(mAfter.NumGC)-int64(mBefore.NumGC),
		cancelled.Load(),
		feed.calls.Load(),
		hitCount, reqCount)
}
