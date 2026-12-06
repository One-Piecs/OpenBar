package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

type countingFeed struct {
	calls atomic.Int32
	bars  []market.Bar
	err   error
	delay time.Duration
}

type barrierFeed struct {
	entered chan struct{}
	release chan struct{}
	bars    []market.Bar
}

func (f *barrierFeed) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]market.Bar, error) {
	close(f.entered)
	select {
	case <-f.release:
		return f.bars, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (*barrierFeed) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	panic("wave data manager must never call Stream")
}
func (*barrierFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) { return nil, nil }
func (*barrierFeed) Watch(context.Context, []string, func(market.Ticker)) error  { return nil }

func (f *countingFeed) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]market.Bar, error) {
	f.calls.Add(1)
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.bars, nil
}

func (f *countingFeed) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	panic("wave data manager must never call Stream")
}

func (f *countingFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) { return nil, nil }
func (f *countingFeed) Watch(context.Context, []string, func(market.Ticker)) error  { return nil }

func TestWaveDataManagerSingleflightAndBoundedCache(t *testing.T) {
	mgr := newWaveDataManager()
	bars := fakeBars(40, 86_400_000)
	feed := &countingFeed{bars: bars, delay: 30 * time.Millisecond}
	key := waveBarKey{Symbol: "US:SPY", Interval: "1d", Session: "eth", Adjustment: "forward"}
	now := time.Now()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ent := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 1000, 86_400_000, time.Minute, now)
			if ent.err != "" || len(ent.bars) != 40 {
				t.Errorf("unexpected fetch result: err=%q len=%d", ent.err, len(ent.bars))
			}
		}()
	}
	wg.Wait()
	if got := feed.calls.Load(); got != 1 {
		t.Fatalf("singleflight expected 1 upstream call, got %d", got)
	}

	// Second call within TTL uses cache.
	ent := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 1000, 86_400_000, time.Minute, now.Add(10*time.Second))
	if len(ent.bars) != 40 || feed.calls.Load() != 1 {
		t.Fatalf("cache hit failed: len=%d calls=%d", len(ent.bars), feed.calls.Load())
	}

	// Cache LRU eviction bound check.
	lru := newWaveLRU[int, int](3)
	for i := 1; i <= 5; i++ {
		lru.put(i, i*10)
	}
	if lru.len() != 3 {
		t.Fatalf("expected LRU cap 3, got %d", lru.len())
	}
	if _, ok := lru.get(1); ok {
		t.Fatal("expected oldest key 1 evicted")
	}
	if v, ok := lru.get(5); !ok || v != 50 {
		t.Fatalf("expected newest key 5 present, got %d %v", v, ok)
	}
}

func TestWaveDataManagerReusesSharedFeedAndIsolatesReplay(t *testing.T) {
	a := testApp()
	if got, ok := a.existingBarsSnapshot("BTCUSDT", "1h"); !ok || len(got) != 600 {
		t.Fatalf("expected existing cell 1h bars reused without remote fetch, ok=%v len=%d", ok, len(got))
	}
	if _, ok := a.existingBarsSnapshot("BTCUSDT", "1d"); ok {
		t.Fatal("unexpected snapshot hit for unsubscribed 1d interval")
	}

	// Replay cache isolation: distinct ReplayAt key never shares live cache.
	mgr := newWaveDataManager()
	liveFeed := &countingFeed{bars: fakeBars(30, 86_400_000)}
	now := time.Now()
	liveKey := waveBarKey{Symbol: "BTCUSDT", Interval: "1d", Session: "default", Adjustment: "none", ReplayAt: 0}
	replayKey := waveBarKey{Symbol: "BTCUSDT", Interval: "1d", Session: "default", Adjustment: "none", ReplayAt: 1700000000000}

	mgr.fetchBarsWithDedupe(context.Background(), liveFeed, liveKey, 0, 1000, 86_400_000, time.Minute, now)
	mgr.fetchBarsWithDedupe(context.Background(), liveFeed, replayKey, 1700000000000, 1000, 86_400_000, time.Minute, now)
	if liveFeed.calls.Load() != 2 {
		t.Fatalf("replay key must be strictly isolated from live cache, calls=%d", liveFeed.calls.Load())
	}
}

func TestWaveMTFRefreshWithoutChartUpdate(t *testing.T) {
	a := testApp()
	chartBars := append([]market.Bar(nil), a.bars...)
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{wave: &waveSeriesState{syncKey: "prior", requestSeq: 3, latestRequestID: 3}}
	a.syncWaveSeries(ind, s, chartBars)
	firstKey := s.wave.syncKey
	firstID := s.wave.latestRequestID
	if len(jobs) != 1 {
		t.Fatalf("expected first MTF request, jobs=%d", len(jobs))
	}

	dailyKey := waveBarKey{Symbol: a.symbol, Interval: "1d", Session: "default", Adjustment: "none"}
	analysisKey := waveAnalysisKey{Symbol: a.symbol, Interval: "1h", DataRev: "old"}
	a.waveData.mu.Lock()
	a.waveData.barsLRU.put(dailyKey, waveBarEntry{bars: []wave.RawBar{{Time: 1}}})
	a.waveData.analysisLRU.put(analysisKey, wave.AnalysisResult{Symbol: a.symbol})
	a.waveData.mu.Unlock()

	oldInterval, oldBars := a.interval, a.bars
	a.interval = "1d"
	a.bars = fakeBars(10, 86_400_000)
	updated := a.bars[len(a.bars)-1]
	updated.C += 2
	a.addBars([]market.Bar{updated})
	if _, ok := a.waveData.barsLRU.get(dailyKey); ok {
		t.Fatal("daily update retained stale MTF bars")
	}
	if _, ok := a.waveData.getCachedAnalysis(analysisKey); ok {
		t.Fatal("daily update retained stale MTF analysis")
	}

	a.interval, a.bars = oldInterval, oldBars
	s.wave.busy = false // the prior test worker is queued, not running
	a.syncWaveSeries(ind, s, chartBars)
	if s.wave.syncKey == firstKey || s.wave.latestRequestID <= firstID || len(jobs) != 2 {
		t.Fatalf("MTF revision did not trigger refresh without chart bar changes: keyChanged=%v id=%d first=%d jobs=%d", s.wave.syncKey != firstKey, s.wave.latestRequestID, firstID, len(jobs))
	}
}

func TestWaveHistoricalRevisionWithUnchangedTail(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	a.spawn = func(func()) {}
	bars := append([]market.Bar(nil), a.bars...)
	a.syncWaveSeries(ind, s, bars)
	before := s.wave.localResult.DataRevision
	last := bars[len(bars)-1]
	changed := bars[10]
	changed.H += 5
	a.addBars([]market.Bar{changed})
	if a.bars[len(a.bars)-1] != last {
		t.Fatal("historical revision test unexpectedly changed the tail bar")
	}
	a.syncWaveSeries(ind, s, a.bars)
	if before == s.wave.localResult.DataRevision {
		t.Fatal("historical OHLC revision with unchanged terminal close did not refresh local data revision")
	}
}

func TestWaveInvalidationDuringInflight(t *testing.T) {
	mgr := newWaveDataManager()
	key := waveBarKey{Symbol: "BTCUSDT", Interval: "1d"}
	feed := &barrierFeed{entered: make(chan struct{}), release: make(chan struct{}), bars: fakeBars(10, 86_400_000)}
	result := make(chan waveBarEntry, 1)
	go func() {
		result <- mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 100, 86_400_000, time.Minute, time.Now())
	}()
	<-feed.entered
	mgr.invalidateInterval(key.Symbol, key.Interval)
	close(feed.release)
	entry := <-result
	if entry.err == "" {
		t.Fatal("inflight fetch survived input invalidation")
	}
	if _, ok := mgr.barsLRU.get(key); ok {
		t.Fatal("invalidated inflight bars were written back to cache")
	}
}
