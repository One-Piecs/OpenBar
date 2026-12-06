package main

import (
	"context"
	"errors"
	"fmt"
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

type cancelAwareFeed struct {
	entered  chan struct{}
	release  chan struct{}
	canceled chan struct{}
}

func (f *cancelAwareFeed) Klines(ctx context.Context, _ string, _ string, _ int64, _ int) ([]market.Bar, error) {
	close(f.entered)
	select {
	case <-f.release:
		return fakeBars(4, 60_000), nil
	case <-ctx.Done():
		close(f.canceled)
		return nil, ctx.Err()
	}
}

func (*cancelAwareFeed) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	panic("wave data manager must never call Stream")
}
func (*cancelAwareFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) { return nil, nil }
func (*cancelAwareFeed) Watch(context.Context, []string, func(market.Ticker)) error  { return nil }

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

func TestWaveLRUOrderIntegrityAndDeleteReinsert(t *testing.T) {
	lru := newWaveLRU[int, int](3)
	for _, k := range []int{1, 2, 3} {
		lru.put(k, k)
	}
	lru.get(1)
	lru.put(4, 4)
	if _, ok := lru.get(2); ok {
		t.Fatal("least-recent key 2 was not evicted")
	}
	lru.delete(3)
	lru.put(3, 30)
	lru.put(5, 5)
	if _, ok := lru.get(3); !ok {
		t.Fatal("reinserted key 3 was evicted ahead of key 1")
	}
	if lru.order.Len() != len(lru.items) {
		t.Fatalf("list size=%d map size=%d", lru.order.Len(), len(lru.items))
	}
	for key, elem := range lru.items {
		entry, ok := elem.Value.(waveLRUEntry[int, int])
		if !ok || entry.key != key {
			t.Fatalf("map/list key mismatch for %d", key)
		}
	}
}

func TestWaveLRUCapacityWithTenThousandKeys(t *testing.T) {
	lru := newWaveLRU[int, int](256)
	for key := range 10_000 {
		lru.put(key, key)
	}
	if got := lru.len(); got != 256 || lru.order.Len() != 256 {
		t.Fatalf("10k insertions left map/list sizes %d/%d", got, lru.order.Len())
	}
	for key := range 9_744 {
		if _, ok := lru.get(key); ok {
			t.Fatalf("expired key %d remains in cache", key)
		}
	}
}

func TestWaveFailureBackoffExpiryAndBound(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &countingFeed{err: errors.New("temporary upstream failure")}
	base := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	key := waveBarKey{Symbol: "US:SPY", Interval: "1d"}
	first := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 10, 86_400_000, time.Minute, base)
	if first.err == "" {
		t.Fatal("expected initial upstream failure")
	}
	mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 10, 86_400_000, time.Minute, base.Add(time.Second))
	if feed.calls.Load() != 1 {
		t.Fatalf("active failure backoff made %d upstream calls", feed.calls.Load())
	}
	mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 10, 86_400_000, time.Minute, base.Add(3*time.Second))
	if feed.calls.Load() != 2 {
		t.Fatalf("expired failure did not retry, calls=%d", feed.calls.Load())
	}
	for i := range 10_000 {
		k := waveBarKey{Symbol: fmt.Sprintf("US:SYM%d", i), Interval: "1d"}
		mgr.fetchBarsWithDedupe(context.Background(), feed, k, 0, 10, 86_400_000, time.Minute, base)
	}
	if got := mgr.failures.len(); got > 128 {
		t.Fatalf("failure backoff entries=%d, want bounded at 128", got)
	}
}

func TestWaveSharedFetchCallerCancellation(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &cancelAwareFeed{entered: make(chan struct{}), release: make(chan struct{}), canceled: make(chan struct{})}
	key := waveBarKey{Symbol: "BTCUSDT", Interval: "1d"}
	now := time.Now()
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderDone := make(chan waveBarEntry, 1)
	go func() {
		leaderDone <- mgr.fetchBarsWithDedupe(leaderCtx, feed, key, 0, 10, 86_400_000, time.Minute, now)
	}()
	<-feed.entered
	mgr.mu.Lock()
	call := mgr.inflight[key]
	mgr.mu.Unlock()
	waiterDone := make(chan waveBarEntry, 1)
	go func() {
		waiterDone <- mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 10, 86_400_000, time.Minute, now)
	}()
	<-call.waiterSignal
	cancelLeader()
	if ent := <-leaderDone; ent.err == "" {
		t.Fatal("canceled leader unexpectedly received success")
	}
	close(feed.release)
	if ent := <-waiterDone; ent.err != "" || len(ent.bars) != 4 {
		t.Fatalf("remaining waiter lost shared fetch: err=%q bars=%d", ent.err, len(ent.bars))
	}
	select {
	case <-feed.canceled:
		t.Fatal("one caller cancellation canceled shared upstream work")
	default:
	}
}

func TestWaveSharedFetchAllCallersCancelled(t *testing.T) {
	mgr := newWaveDataManager()
	feed := &cancelAwareFeed{entered: make(chan struct{}), release: make(chan struct{}), canceled: make(chan struct{})}
	key := waveBarKey{Symbol: "BTCUSDT", Interval: "1d"}
	now := time.Now()
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	done1, done2 := make(chan waveBarEntry, 1), make(chan waveBarEntry, 1)
	go func() { done1 <- mgr.fetchBarsWithDedupe(ctx1, feed, key, 0, 10, 86_400_000, time.Minute, now) }()
	<-feed.entered
	mgr.mu.Lock()
	call := mgr.inflight[key]
	mgr.mu.Unlock()
	go func() { done2 <- mgr.fetchBarsWithDedupe(ctx2, feed, key, 0, 10, 86_400_000, time.Minute, now) }()
	<-call.waiterSignal
	cancel1()
	cancel2()
	if (<-done1).err == "" || (<-done2).err == "" {
		t.Fatal("all-canceled callers unexpectedly succeeded")
	}
	<-feed.canceled
	<-call.done
	mgr.mu.Lock()
	inflight := len(mgr.inflight)
	mgr.mu.Unlock()
	if inflight != 0 {
		t.Fatalf("all-canceled fetch remained inflight: %d", inflight)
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
