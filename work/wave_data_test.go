package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
)

type countingFeed struct {
	calls atomic.Int32
	bars  []market.Bar
	err   error
	delay time.Duration
}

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
func (f *countingFeed) Watch(context.Context, []string, func(market.Ticker)) error { return nil }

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
