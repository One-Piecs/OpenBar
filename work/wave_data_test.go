package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"strings"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

type waveCountingFeed struct {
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

func (f *waveCountingFeed) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]market.Bar, error) {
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

func (f *waveCountingFeed) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	panic("wave data manager must never call Stream")
}

func (f *waveCountingFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) { return nil, nil }
func (f *waveCountingFeed) Watch(context.Context, []string, func(market.Ticker)) error  { return nil }

func TestWaveDataManagerSingleflightAndBoundedCache(t *testing.T) {
	mgr := newWaveDataManager()
	bars := fakeBars(40, 86_400_000)
	feed := &waveCountingFeed{bars: bars, delay: 30 * time.Millisecond}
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
	feed := &waveCountingFeed{err: errors.New("temporary upstream failure")}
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
	waiterDone := make(chan waveBarEntry, 1)
	go func() {
		waiterDone <- mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 10, 86_400_000, time.Minute, now)
	}()
	waitForInflightWaiters(t, mgr, key, 2)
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
	waitForInflightWaiters(t, mgr, key, 2)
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
	if got, ok := a.existingBarsSnapshot("BTCUSDT", "1h", 0); !ok || len(got) != 600 {
		t.Fatalf("expected existing cell 1h bars reused without remote fetch, ok=%v len=%d", ok, len(got))
	}
	if _, ok := a.existingBarsSnapshot("BTCUSDT", "1d", 0); ok {
		t.Fatal("unexpected snapshot hit for unsubscribed 1d interval")
	}

	// Replay cache isolation: distinct ReplayAt key never shares live cache.
	mgr := newWaveDataManager()
	liveFeed := &waveCountingFeed{bars: fakeBars(30, 86_400_000)}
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
	a.bars = makeClosedMarketBars(10, 86_400_000, 0)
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
	jobs[0]()
	a.syncWaveSeries(ind, s, chartBars)
	if s.wave.syncKey == firstKey || s.wave.latestRequestID <= firstID || len(jobs) != 2 {
		t.Fatalf("MTF revision did not trigger refresh without chart bar changes: keyChanged=%v id=%d first=%d jobs=%d", s.wave.syncKey != firstKey, s.wave.latestRequestID, firstID, len(jobs))
	}
}

func TestWaveLiveAnalysisCacheHitAcrossTicks(t *testing.T) {
	a := testApp()
	daily := makeClosedMarketBars(300, 86_400_000, 0)
	hourly := makeClosedMarketBars(240, 3_600_000, 0)
	var calls atomic.Int32
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			calls.Add(1)
			if iv == "1d" {
				return daily, nil
			}
			return hourly, nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	a.bars = hourly

	s1 := &series{}
	a.series[ind.ID] = s1
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	a.syncWaveSeries(ind, s1, hourly)
	jobs[0]()
	if !s1.wave.hasResult || a.waveData.analysisLRU.len() != 1 || a.waveData.analysisMisses != 1 {
		t.Fatalf("expected 1 cached analysis entry after first run, len=%d misses=%d hasResult=%v",
			a.waveData.analysisLRU.len(), a.waveData.analysisMisses, s1.wave.hasResult)
	}

	// Simulate a second request 200ms later (still same bar/session window) on a fresh series.
	a.clock += 200
	s2 := &series{}
	a.series[ind.ID] = s2
	a.syncWaveSeries(ind, s2, hourly)
	jobs[1]()
	if !s2.wave.hasResult || a.waveData.analysisHits != 1 {
		t.Fatalf("expected live analysisLRU hit across 200ms tick, hasResult=%v hits=%d misses=%d",
			s2.wave.hasResult, a.waveData.analysisHits, a.waveData.analysisMisses)
	}
}

func TestWaveMultiPaneInvalidationAndSourceSwitch(t *testing.T) {
	set := defaultSettings()
	set.Layout = "2h"
	set.Charts = []chartSettings{
		{Symbol: "US:AAPL", Interval: "1h"},
		{Symbol: "US:AAPL", Interval: "1d"},
	}
	a := testAppFrom(set)
	wk, _ := kindOf("wave")
	a.on(a.cells[0], func() {
		a.addIndicator(wk)
		s0 := &series{wave: &waveSeriesState{syncKey: "k0", requestSeq: 1, latestRequestID: 1, resultRequestID: 1, hasResult: true, result: wave.AnalysisResult{Symbol: "US:AAPL"}}}
		a.series[a.indicators[0].ID] = s0
	})
	a.on(a.cells[1], func() {
		a.bars = makeClosedMarketBars(40, 86_400_000, 0)
		a.loading = false
		updated := a.bars[len(a.bars)-1]
		updated.C += 3
		a.addBars([]market.Bar{updated})
	})

	s0 := a.cells[0].series[a.cells[0].indicators[0].ID]
	if s0.wave.syncKey != "" || s0.wave.latestRequestID <= 1 || s0.wave.resultRequestID != 0 {
		t.Fatalf("daily update in cell 1 did not invalidate cell 0 wave state: %+v", s0.wave)
	}

	// Verify DataSource tag isolates Hub vs non-Hub and Hub URL switches.
	tagHub := waveSourceTag(a, "US:AAPL")
	a.set.HubURL = "http://127.0.0.1:9999"
	tagURL := waveSourceTag(a, "US:AAPL")
	a.set.HubOff = true
	tagOff := waveSourceTag(a, "US:AAPL")
	if tagHub == tagURL || tagHub == tagOff || tagURL == tagOff {
		t.Fatalf("waveSourceTag failed to distinguish Hub/URL/off: %q %q %q", tagHub, tagURL, tagOff)
	}
}

func TestWaveReplaySnapshotSkipsShortPeerHistoryAndFullSupersedesLocal(t *testing.T) {
	dir := t.TempDir()
	a := testAppFrom(defaultSettings())
	a.file = filepath.Join(dir, "settings.json")
	defer a.close()
	// Build deterministic daily (300d) and hourly (1400h) bars aligned to the recent window
	// with a clear swing inside the hourly window so both local fallback and full MTF 1H produce active snapshots.
	nowAnchor := time.Now().Add(-4*time.Hour).UnixMilli()/3_600_000*3_600_000 - 3_600_000
	hourly := make([]market.Bar, 1400)
	price := 100.0
	for i := range hourly {
		delta := 0.2
		switch {
		case i < 400:
			delta = 0.25
		case i < 650:
			delta = -0.55 // clear higher-degree trough around bar 650 inside hourly coverage
		default:
			cycle := (i - 650) % 48
			switch {
			case cycle < 14:
				delta = 1.35
			case cycle < 22:
				delta = -0.95
			case cycle < 38:
				delta = 1.45
			default:
				delta = -1.05
			}
		}
		o := price
		c := math.Max(10.0, o+delta)
		hourly[i] = market.Bar{
			T: nowAnchor - int64(len(hourly)-1-i)*3_600_000,
			O: o,
			H: math.Max(o, c) + 0.6,
			L: math.Min(o, c) - 0.6,
			C: c,
			V: 1200,
		}
		price = c
	}
	byDay := map[int64]*market.Bar{}
	var dayKeys []int64
	for _, h := range hourly {
		dayT := (h.T / 86_400_000) * 86_400_000
		d, ok := byDay[dayT]
		if !ok {
			cp := h
			cp.T = dayT
			byDay[dayT] = &cp
			dayKeys = append(dayKeys, dayT)
			continue
		}
		d.H = max(d.H, h.H)
		d.L = min(d.L, h.L)
		d.C = h.C
		d.V += h.V
	}
	daily := make([]market.Bar, 0, 300)
	firstDayT := dayKeys[0]
	for i := 260; i > 0; i-- {
		p := math.Max(20.0, 100.0-float64(i)*0.15)
		daily = append(daily, market.Bar{
			T: firstDayT - int64(i)*86_400_000,
			O: p - 0.2, H: p + 0.8, L: p - 0.8, C: p, V: 10000,
		})
	}
	for _, k := range dayKeys {
		daily = append(daily, *byDay[k])
	}
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return daily, nil
			}
			return hourly, nil
		}}
	}

	// Peer feed starting strictly after replayAt must not be reused.
	key := a.feedKey("BTCUSDT", "1d")
	peer := &cell{symbol: "BTCUSDT", interval: "1d", bars: daily[len(daily)-10:]}
	a.feeds[key] = &sharedFeed{key: key, cells: []*cell{peer}}
	if _, ok := a.existingBarsSnapshot("BTCUSDT", "1d", daily[10].T); ok {
		t.Fatal("existingBarsSnapshot returned peer bars starting after replayAt")
	}

	// Local fallback creates a "local" snapshot; completing MTF must supersede it with "full".
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	a.series[ind.ID] = s
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.bars = hourly
	a.syncWaveSeries(ind, s, hourly)
	if s.wave.snapshot == nil || s.wave.snapshot.SourceMode != "local" {
		t.Fatalf("expected initial local snapshot, got %+v", s.wave.snapshot)
	}
	jobs[0]()
	if !s.wave.hasResult || s.wave.err != "" {
		t.Fatalf("MTF job failed: hasResult=%v err=%q", s.wave.hasResult, s.wave.err)
	}
	if s.wave.snapshot == nil || s.wave.snapshot.SourceMode != "full" {
		deg := a.selectedWaveDegree(s.wave.result)
		row := s.wave.result.Levels[deg]
		t.Fatalf("full MTF result did not supersede local snapshot (deg=%s status=%q msg=%q active=%+v): %+v",
			deg, row.Status, row.Message, row.Active, s.wave.snapshot)
	}
	if len(s.wave.snapshotHist) == 0 || s.wave.snapshotHist[0].Status != "superseded" {
		t.Fatalf("expected prior local snapshot archived as superseded, got %+v", s.wave.snapshotHist)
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

func waitForInflightWaiters(t *testing.T, mgr *waveDataManager, key waveBarKey, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mgr.mu.Lock()
		call := mgr.inflight[key]
		n := 0
		if call != nil {
			n = call.waiters
		}
		mgr.mu.Unlock()
		if n >= want {
			return
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d inflight waiters on %+v", want, key)
}

func TestWaveLRUWeightEviction(t *testing.T) {
	lru := newWeightedWaveLRU[string, []byte](64, 1024, func(v []byte) int64 { return int64(len(v)) })
	for i := range 10 {
		lru.put(fmt.Sprintf("k%d", i), make([]byte, 300))
	}
	if lru.bytes() > 1024 || lru.len() > 3 {
		t.Fatalf("weighted LRU exceeded byte budget: len=%d bytes=%d", lru.len(), lru.bytes())
	}
	// Overwriting an existing key with larger weight shrinks older entries if needed.
	lru.put("k9", make([]byte, 900))
	if lru.bytes() > 1024 {
		t.Fatalf("overwrite broke byte budget: len=%d bytes=%d", lru.len(), lru.bytes())
	}
}

func TestWaveLRU10000KeysMemoryBound(t *testing.T) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	mgr := newWaveDataManager()
	barsPayload := make([]wave.RawBar, 500)
	for i := range 10_000 {
		sym := fmt.Sprintf("US:SYM%d", i)
		mgr.barsLRU.put(waveBarKey{Symbol: sym, Interval: "1d"}, waveBarEntry{bars: barsPayload, fetchedAt: time.Now()})
		mgr.fullSeriesLRU.put(waveFullSeriesKey{Symbol: sym, Interval: "1d"}, waveFullSeriesEntry{
			states: make([]wave.BarWaveState, 200),
			times:  make([]int64, 200),
		})
	}
	runtime.GC()
	runtime.ReadMemStats(&after)

	if mgr.barsLRU.bytes() > waveBarsMaxBytes || mgr.barsLRU.len() > 64 {
		t.Fatalf("barsLRU exceeded bounds after 10k keys: len=%d bytes=%d", mgr.barsLRU.len(), mgr.barsLRU.bytes())
	}
	if mgr.fullSeriesLRU.bytes() > waveFullMaxBytes || mgr.fullSeriesLRU.len() > 32 {
		t.Fatalf("fullSeriesLRU exceeded bounds after 10k keys: len=%d bytes=%d", mgr.fullSeriesLRU.len(), mgr.fullSeriesLRU.bytes())
	}
	growth := int64(after.HeapInuse) - int64(before.HeapInuse)
	if growth > 64<<20 {
		t.Fatalf("heap grew unexpectedly by %d MB after 10k insertions", growth>>20)
	}
}

func TestWaveFailureBackoffTimingAndTimeout(t *testing.T) {
	mgr := newWaveDataManager()
	// DeadlineExceeded (upstream timeout) must trigger failure backoff.
	toFeed := &waveCountingFeed{err: context.DeadlineExceeded}
	base := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	k1 := waveBarKey{Symbol: "US:NVDA", Interval: "1d"}
	res := mgr.fetchBarsWithDedupe(context.Background(), toFeed, k1, 0, 10, 86_400_000, time.Minute, base)
	if res.err == "" {
		t.Fatal("expected timeout error")
	}
	mgr.fetchBarsWithDedupe(context.Background(), toFeed, k1, 0, 10, 86_400_000, time.Minute, base.Add(time.Second))
	if toFeed.calls.Load() != 1 {
		t.Fatalf("DeadlineExceeded did not honor backoff: calls=%d", toFeed.calls.Load())
	}

	// Completion-time backoff starts after Klines finishes, not before slow Klines starts.
	slowFeed := &waveCountingFeed{err: errors.New("503"), delay: 40 * time.Millisecond}
	k2 := waveBarKey{Symbol: "US:MSFT", Interval: "1d"}
	mgr.fetchBarsWithDedupe(context.Background(), slowFeed, k2, 0, 10, 86_400_000, time.Minute, base)
	mgr.mu.Lock()
	failEnt, ok := mgr.failures.get(k2)
	mgr.mu.Unlock()
	if !ok || !failEnt.failedAt.After(base) {
		t.Fatalf("failure backoff timestamp not computed from completion time: start=%v failedAt=%v", base, failEnt.failedAt)
	}
}

func TestWaveSingleflightCoalescing(t *testing.T) {
	TestWaveDataManagerSingleflightAndBoundedCache(t)
}

func TestWaveSingleflightPartialCancelKeepsSharedFetch(t *testing.T) {
	TestWaveSharedFetchCallerCancellation(t)
}

func TestWaveSingleflightAllCancelAbortsUpstream(t *testing.T) {
	TestWaveSharedFetchAllCallersCancelled(t)
}

func TestWaveInvalidationDetachesStaleInflight(t *testing.T) {
	mgr := newWaveDataManager()
	key := waveBarKey{Symbol: "US:AAPL", Interval: "1d"}
	firstRelease := make(chan struct{})
	firstEntered := make(chan struct{})
	var callNum atomic.Int32
	feed := &gatedWaveFeed{fn: func(_ context.Context, _ string, _ string, _ int64, _ int) ([]market.Bar, error) {
		n := callNum.Add(1)
		if n == 1 {
			close(firstEntered)
			<-firstRelease
			return fakeBars(10, 86_400_000), nil
		}
		return fakeBars(20, 86_400_000), nil
	}}

	ch1 := make(chan waveBarEntry, 1)
	go func() {
		ch1 <- mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 100, 86_400_000, time.Minute, time.Now())
	}()
	<-firstEntered

	// Invalidate while call #1 is in flight: new caller MUST NOT coalesce onto stale call #1.
	mgr.invalidateSymbol(key.Symbol)
	ent2 := mgr.fetchBarsWithDedupe(context.Background(), feed, key, 0, 100, 86_400_000, time.Minute, time.Now())
	if ent2.err != "" || len(ent2.bars) != 20 {
		t.Fatalf("post-invalidation caller failed to run fresh fetch: err=%q bars=%d", ent2.err, len(ent2.bars))
	}
	close(firstRelease)
	ent1 := <-ch1
	if ent1.err == "" {
		t.Fatal("stale pre-invalidation fetch erroneously succeeded")
	}
	if cached, ok := mgr.barsLRU.get(key); !ok || len(cached.bars) != 20 {
		t.Fatalf("cache should contain fresh 20 bars, got ok=%t len=%d", ok, len(cached.bars))
	}
}

func TestWaveFetchPanicAndNilFeedSafety(t *testing.T) {
	mgr := newWaveDataManager()
	key := waveBarKey{Symbol: "US:PANIC", Interval: "1d"}
	ent := mgr.fetchBarsWithDedupe(context.Background(), nil, key, 0, 10, 86_400_000, time.Minute, time.Now())
	if ent.err == "" {
		t.Fatal("expected clean error for nil feed")
	}

	panicFeed := &gatedWaveFeed{fn: func(context.Context, string, string, int64, int) ([]market.Bar, error) {
		panic("boom upstream")
	}}
	entPanic := mgr.fetchBarsWithDedupe(context.Background(), panicFeed, key, 0, 10, 86_400_000, time.Minute, time.Now())
	if entPanic.err == "" {
		t.Fatal("expected clean error on feed panic without deadlock")
	}
	// Semaphore slot must have been released cleanly.
	if len(mgr.sem) != 0 {
		t.Fatalf("semaphore slot leaked after panic: %d", len(mgr.sem))
	}
}

func TestWaveEpochsBoundedMonotonic(t *testing.T) {
	mgr := newWaveDataManager()
	var prev uint64
	for i := range 2_000 {
		sym := fmt.Sprintf("US:EP%d", i)
		mgr.invalidateSymbol(sym)
		ep := mgr.symbolEpoch(sym)
		if ep <= prev {
			t.Fatalf("epoch not strictly monotonic at %d: %d <= %d", i, ep, prev)
		}
		prev = ep
	}
	if mgr.epochs.len() > waveMaxTrackedEpochs {
		t.Fatalf("epochs map exceeded bound %d: %d", waveMaxTrackedEpochs, mgr.epochs.len())
	}
}

func TestWaveManagerCloseAndIndicatorDeleteCleanup(t *testing.T) {
	a := testApp()
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	ind := a.findIndicatorByKind("wave")
	canceled := false
	s := a.seriesFor(ind)
	s.wave = &waveSeriesState{cancel: func() { canceled = true }}

	a.deleteIndicator(ind.ID)
	if !canceled || !s.wave.detached {
		t.Fatalf("deleteIndicator did not detach/cancel wave state: canceled=%t detached=%t", canceled, s.wave.detached)
	}

	// shutdown and close abort waveDataManager lifecycle cleanly.
	a.shutdown()
	if a.waveData.ctx.Err() == nil {
		t.Fatal("shutdown did not cancel waveDataManager lifecycle context")
	}
	ent := a.waveData.fetchBarsWithDedupe(context.Background(), &waveCountingFeed{bars: fakeBars(10, 86_400_000)}, waveBarKey{Symbol: "BTCUSDT", Interval: "1d"}, 0, 10, 86_400_000, time.Minute, time.Now())
	if ent.err == "" {
		t.Fatal("closed waveDataManager accepted new fetch")
	}
}

func TestMarketWaveHubAuxiliaryBasisPinned(t *testing.T){
	a:=testApp()
	a.waveFeed=nil
	a.set.HubOff=false
	a.symbol,a.interval="US:AAPL","1h"
	feed,ok:=a.waveFeedFor(a.symbol).(market.PinnedHistory)
	if !ok||feed.ChartAdjustment(a.symbol,a.interval)!="none"{t.Fatalf("intraday wave feed=%+v",feed)}
	if waveAdjustmentFor(a,a.symbol,"1d")!="forward"{t.Fatal("daily chart basis changed")}
	if _,ok:=a.existingBarsSnapshot(a.symbol,"1d",0);ok{t.Fatal("mixed basis peer accepted")}
	a.interval="1d"
	feed,ok=a.waveFeedFor(a.symbol).(market.PinnedHistory)
	if !ok||feed.ChartAdjustment(a.symbol,a.interval)!="forward"{t.Fatalf("daily wave feed=%+v",feed)}
	a.cell.marketSource=&marketSourceEpoch{source:market.ChartSecondary}
	if a.waveFeedFor(a.symbol)!=nil{t.Fatal("unverified fallback used for full wave")}
}

func TestMarketWaveOldGenerationCannotRepopulateFullCache(t *testing.T){
	m:=newWaveDataManager()
	defer m.close()
	k:=waveFullSeriesKey{Symbol:"US:AAPL",Interval:"1h"}
	epoch:=m.symbolEpoch(k.Symbol)
	m.invalidateSymbol(k.Symbol)
	if m.putFullSeriesAtEpoch(k,waveFullSeriesEntry{},epoch){t.Fatal("stale full cache write accepted")}
	if _,ok:=m.getCachedFullSeries(k);ok{t.Fatal("stale cache entry exists")}
	if !m.putFullSeriesAtEpoch(k,waveFullSeriesEntry{},m.symbolEpoch(k.Symbol)){t.Fatal("current cache write rejected")}
}

func TestWaveHubHistoryDiagnostic(t *testing.T) {
	for raw, want := range map[string]string{
		"longbridge hub: ambiguous history row": "AMBIGUOUS_HISTORY",
		"conflicting longbridge candle timestamp": "CONFLICTING_CANDLES",
		"invalid longbridge candle session": "INVALID_SESSION",
		"invalid longbridge candle": "INVALID_OHLCV",
		"request https://private.example/?token=secret": "HUB_REQUEST_FAILED",
	} {
		if got := waveHubHistoryDiagnostic(errors.New(raw)); got != want {
			t.Fatalf("diagnostic=%q want=%q", got, want)
		}
	}
	if got := waveHubHistoryDiagnostic(context.DeadlineExceeded); got != "TIMEOUT" {
		t.Fatalf("timeout diagnostic=%q", got)
	}
}

func TestWaveDailyPageDiagnosticSanitized(t *testing.T){
	raw:="wave daily history: HTTP 502 UPSTREAM_ERROR (123) | history count=1000 cursor=1796000000000 retry=0"
	got:=waveDiagnosticDetail(raw)
	for _,part:=range []string{"HTTP 502 UPSTREAM_ERROR (123)","1000","1796000000000"}{
		if !strings.Contains(got,part){t.Fatalf("diagnostic lost %q: %q",part,got)}
	}
	if got:=waveDiagnosticDetail("wave daily history: HTTP 502 https://private.example/?token=secret");strings.Contains(got,"secret"){t.Fatal("leaked server message")}
}

func TestWaveWorkspaceStableDegreeList(t *testing.T){
	res:=wave.AnalysisResult{Order:[]wave.Degree{wave.Degree4H},Levels:map[wave.Degree]*wave.LevelResult{wave.Degree4H:{Level:wave.Degree4H}}}
	order:=waveWorkspaceDegrees(res)
	if len(order)!=6||order[0]!=wave.Degree3M||order[5]!=wave.Degree1H{t.Fatalf("unexpected degrees %v",order)}
	if waveWorkspaceDegreeAvailable(res,wave.Degree1D)||waveWorkspaceDegreeAvailable(res,wave.Degree4H){t.Fatal("empty level became selectable")}
	if waveParentMissingLabel(wave.Degree4H,false)!="父级未获取"{t.Fatal("local level was labeled highest")}
}
func TestWaveSnapshotViewContextGuard(t *testing.T){
	snap:=&waveSnapshot{Symbol:"US:SOXS",Timeframe:"4h",Session:"eth",Adjustment:"none",ConfigHash:"cfg"}
	if !waveSnapshotMatchesView(snap,"US:SOXS","4h","eth","none","cfg",false,false){t.Fatal("matching snapshot hidden")}
	for _,tc:=range []struct{sym,tf,session,adj,cfg string;replay bool}{
		{"US:SOXL","4h","eth","none","cfg",false},
		{"US:SOXS","1d","eth","none","cfg",false},
		{"US:SOXS","4h","rth","none","cfg",false},
		{"US:SOXS","4h","eth","forward","cfg",false},
		{"US:SOXS","4h","eth","none","new",false},
		{"US:SOXS","4h","eth","none","cfg",true},
	}{if waveSnapshotMatchesView(snap,tc.sym,tc.tf,tc.session,tc.adj,tc.cfg,false,tc.replay){t.Fatalf("cross-context snapshot %+v",tc)}}
}

func TestWaveRecentDailyRecoveryPolicy(t *testing.T){
	for _,tc:=range []struct{err string;want bool}{
		{"HTTP 502 INVALID_VENDOR_CANDLES | seed count=1000 cursor=0 retry=0",true},
		{"HTTP 502 INVALID_VENDOR_CANDLES",true},
		{"HTTP 503 HISTORY_QUOTA_EXCEEDED",false},
		{"HTTP 502 UPSTREAM_ERROR",false},
		{"ENDPOINT_RESYNC",false},
		{"HTTP 502 INVALID_VENDOR_CANDLES extra",false},
	}{if waveCanRecoverRecentDaily(tc.err)!=tc.want{t.Fatalf("unexpected policy for %q",tc.err)}}
	key:=waveBarKey{Symbol:"US:SOXS",Interval:"1d"}
	recent:=key;recent.RecentOnly=true
	if key==recent{t.Fatal("recent history shares full cache key")}
}
func TestWaveRecentDailyWindowRejectsGaps(t *testing.T){
	cal:=wave.LookupCalendar("XNYS")
	var raw []wave.RawBar
	start:=time.Date(2026,1,5,12,0,0,0,cal.Loc)
	for day:=start;len(raw)<65;day=day.AddDate(0,0,1){
		window,ok:=cal.SessionWindowFor(day);if !ok{continue}
		raw=append(raw,wave.RawBar{Time:time.Date(day.Year(),day.Month(),day.Day(),0,0,0,0,time.UTC).UnixMilli(),CloseTime:window.Close.UnixMilli(),Open:11.9,High:12.47,Low:11.8,Close:12.3,Volume:48695578})
	}
	asOf:=time.UnixMilli(raw[len(raw)-1].CloseTime)
	if bars,ok:=waveRecentDailyWindow(raw,"XNYS",asOf);!ok||len(bars)!=65{t.Fatal("valid recent history rejected")}
	gap:=append(append([]wave.RawBar{},raw[:20]...),raw[21:]...)
	if _,ok:=waveRecentDailyWindow(gap,"XNYS",asOf);ok{t.Fatal("missing session accepted")}
	bad:=append([]wave.RawBar{},raw...);bad[20].Low=12.05
	if _,ok:=waveRecentDailyWindow(bad,"XNYS",asOf);ok{t.Fatal("SOXS invalid OHLC accepted")}
	if _,ok:=waveRecentDailyWindow(raw[:64],"XNYS",asOf);ok{t.Fatal("stale tail accepted")}
}

func TestWaveVendorFailureReferenceGuardAndRecoveryDiagnostic(t *testing.T){
	raw:="wave daily history: HTTP 502 INVALID_VENDOR_CANDLES | seed count=1000 cursor=0 retry=0\nwave recent daily 500: RECENT_GAP 2026-11-16"
	state:=&waveSeriesState{err:raw}
	if !waveVendorHistoryFailed(state){t.Fatal("vendor failure not recognized")}
	if waveVendorHistoryFailed(&waveSeriesState{err:"wave daily history: HTTP 502 UPSTREAM_ERROR"}){t.Fatal("transport error incorrectly classified")}
	msg:=waveDiagnosticDetail(raw)
	if !strings.Contains(msg,"500")||!strings.Contains(msg,"RECENT_GAP 2026-11-16"){t.Fatalf("recent failure lost: %s",msg)}
	if strings.Contains(waveDiagnosticDetail(raw+"\nwave recent daily 200: https://private.example/?token=secret"),"secret"){t.Fatal("unsafe recovery detail")}
}

func TestWaveRecentDailySuffixTrimsLastGapWithoutJoining(t *testing.T){
	cal:=wave.LookupCalendar("XNYS")
	var raw []wave.RawBar
	for day:=time.Date(2026,3,2,12,0,0,0,cal.Loc);len(raw)<180;day=day.AddDate(0,0,1){
		window,ok:=cal.SessionWindowFor(day);if !ok{continue}
		raw=append(raw,wave.RawBar{Time:time.Date(day.Year(),day.Month(),day.Day(),0,0,0,0,time.UTC).UnixMilli(),CloseTime:window.Close.UnixMilli(),Open:11.9,High:12.47,Low:11.8,Close:12.3,Volume:48695578})
	}
	asOf:=time.UnixMilli(raw[len(raw)-1].CloseTime)
	gapIndex:=-1
	for j,b:=range raw{if waveRecentDailyLabel(b,"XNYS")=="2026-07-14"{gapIndex=j;break}}
	if gapIndex<0||len(raw)-gapIndex-1<60{t.Fatal("fixture missing observed gap or adequate tail")}
	gapped:=append(append(append([]wave.RawBar{},raw[:10]...),raw[11:gapIndex]...),raw[gapIndex+1:]...)
	suffix,gap,reason:=waveRecentDailySuffix(gapped,"XNYS",asOf,true)
	if reason!=""||gap!="2026-07-14"||len(suffix)!=len(raw)-gapIndex-1||suffix[0]!=raw[gapIndex+1]||suffix[len(suffix)-1]!=raw[len(raw)-1]{t.Fatalf("incorrect suffix: gap=%s reason=%s len=%d",gap,reason,len(suffix))}
	if _,_,reason:=waveRecentDailySuffix(gapped,"XNYS",asOf,false);!strings.HasPrefix(reason,"RECENT_GAP "){t.Fatal("strict path accepted gaps")}
	short:=append(append([]wave.RawBar{},raw[:150]...),raw[151:]...)
	if _,_,reason:=waveRecentDailySuffix(short,"XNYS",asOf,true);!strings.HasPrefix(reason,"RECENT_SUFFIX_TOO_SHORT "){t.Fatalf("short tail accepted: %s",reason)}
	if _,_,reason:=waveRecentDailySuffix(gapped[:len(gapped)-1],"XNYS",asOf,true);!strings.HasPrefix(reason,"RECENT_STALE "){t.Fatal("stale tail accepted")}
	bad:=append([]wave.RawBar{},gapped...);bad[20].Low=12.05
	if _,_,reason:=waveRecentDailySuffix(bad,"XNYS",asOf,true);reason!="RECENT_INVALID_ROWS"{t.Fatalf("invalid input accepted: %s",reason)}
}

func TestWaveVendorHistoryFailureBackoffAndScopedRetry(t *testing.T){
	mgr:=newWaveDataManager();defer mgr.close()
	now:=time.Date(2026,12,11,0,0,0,0,time.UTC)
	raw:="HTTP 502 INVALID_VENDOR_CANDLES | seed count=1000 cursor=0 retry=0"
	key:=waveBarKey{Symbol:"US:SOXS",Interval:"1d",Session:"eth",Adjustment:"none",DataSource:"hub-epoch-1"}
	feed:=&waveCountingFeed{err:errors.New(raw)}
	mgr.fetchBarsWithDedupe(context.Background(),feed,key,0,2200,86_400_000,time.Minute,now)
	mgr.invalidateInterval(key.Symbol,"1d")
	mgr.invalidateSymbol(key.Symbol)
	mgr.fetchBarsWithDedupe(context.Background(),feed,key,0,2200,86_400_000,time.Minute,now.Add(time.Minute))
	if feed.calls.Load()!=1{t.Fatalf("vendor failure retried: %d",feed.calls.Load())}
	gate:=wavePanelFailureKey(key.Symbol,key.Session,key.Adjustment,key.DataSource)
	msg:="wave daily history: "+raw+"\nwave recent daily 500: RECENT_SUFFIX_TOO_SHORT 2026-07-14"
	mgr.rememberPanelFailure(gate,msg,now)
	mgr.rememberPanelFailure(gate,msg,now.Add(time.Minute))
	mgr.invalidateInterval(key.Symbol,"1d")
	if f,ok:=mgr.panelFailure(gate,now.Add(3*time.Minute));!ok||f.err!=msg||!f.expiresAt.Equal(now.Add(waveVendorFailureBackoff)){t.Fatal("shared gate lost or extended")}
	other:=gate;other.Adjustment="forward"
	mgr.rememberPanelFailure(other,msg,now)
	if mgr.retryPanelDaily(gate,now.Add(time.Second)){t.Fatal("rapid manual retry allowed")}
	if !mgr.retryPanelDaily(gate,now.Add(3*time.Second)){t.Fatal("manual retry blocked")}
	if _,ok:=mgr.panelFailure(gate,now.Add(3*time.Second));ok{t.Fatal("manual retry left gate active")}
	if _,ok:=mgr.panelFailure(other,now.Add(3*time.Second));!ok{t.Fatal("manual retry cleared other basis")}
	mgr.fetchBarsWithDedupe(context.Background(),feed,key,0,2200,86_400_000,time.Minute,now.Add(4*time.Second))
	if feed.calls.Load()!=2{t.Fatal("manual retry did not permit new request")}
	if _,ok:=mgr.panelFailure(other,now.Add(waveVendorFailureBackoff));ok{t.Fatal("expired gate retained")}
	if waveHistoryFailureDelay(key,"HTTP 503 UPSTREAM_ERROR")!=waveFailureBackoff{t.Fatal("transient policy changed")}
}
