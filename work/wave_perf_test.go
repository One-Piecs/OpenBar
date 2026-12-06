package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"candle/wave"
)

func TestWavePerfMultiChartConcurrentFetch(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &countingFeed{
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
	feed := &countingFeed{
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
	oldGen := cell.waveReplayGen
	a.resetWaveReplayState()
	if cell.waveReplayGen <= oldGen {
		t.Fatalf("expected waveReplayGen to increment on reset (%d -> %d)", oldGen, cell.waveReplayGen)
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
	feed := &countingFeed{err: errors.New("upstream 503")}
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
