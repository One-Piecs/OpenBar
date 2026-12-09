package main

import (
	"context"
	"testing"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

func TestNativeAutoSyncAllowsSecondSymbol(t *testing.T) {
	g := &autoSyncGate{rolling: true}
	now := time.Now()
	k := autoSyncKey{dataset: v3feed.Dataset{Symbol: "META.US"}, interval: v3feed.Interval{Start: 1, End: 2}}
	fn := func() error { return nil }
	if err := g.run(context.Background(), k, now, fn); err != nil {
		t.Fatal(err)
	}
	k.dataset.Symbol = "NVDA.US"
	if err := g.run(context.Background(), k, now.Add(time.Second), fn); err != nil {
		t.Fatal("second symbol denied", err)
	}
	k.interval.End++
	if err := g.run(context.Background(), k, now.Add(2*time.Second), fn); err == nil {
		t.Fatal("same-symbol cooldown bypass")
	}
}

func TestV3DesktopBackupDisplayIsolation(t *testing.T) {
	a := testApp()
	a.set.HubOff, a.set.HubV2 = false, false
	now := time.Now()
	sym := "US:AAPL"
	a.v3FallbackQuotes = map[string]fallbackDisplayQuote{sym: {ticker: market.Ticker{Symbol: sym, Last: 42}, received: now, source: "Yahoo Finance"}}
	if q, ok := a.displayQuote(sym); !ok || q.Last != 42 {
		t.Fatal(q, ok)
	}
	if got := a.quotes[sym]; got.Last == 42 {
		t.Fatal("backup entered execution cache")
	}
	if _, ok := a.fallbackDisplayTicker(sym, now.Add(3*time.Minute)); ok {
		t.Fatal("expired backup")
	}
	if _, ok := a.v3FallbackFeed(sym).(market.Yahoo); !ok {
		t.Fatal("wrong US backup")
	}
	if _, ok := a.v3FallbackFeed("HKEX:00700").(market.Eastmoney); !ok {
		t.Fatal("wrong HK backup")
	}
	a.v3PulledQuotes = map[string]v3feed.Quote{sym: {Symbol: "AAPL.US", Last: "100", EventAt: now.Add(-time.Second).UnixMilli(), ReceivedAt: now.UnixMilli()}}
	if q, ok := a.displayQuote(sym); !ok || q.Last != 100 {
		t.Fatal("valid provider quote did not take priority", q, ok)
	}
}

type desktopFallbackFixture struct {
	market.Feed
	cancel context.CancelFunc
	bars   []market.Bar
}

func (f *desktopFallbackFixture) Klines(context.Context, string, string, int64, int) ([]market.Bar, error) {
	return f.bars, nil
}

func (f *desktopFallbackFixture) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	f.cancel()
	return context.Canceled
}

func (f *desktopFallbackFixture) FeedSource() string { return "fixture backup" }

func TestV3ChartFailureAdoptsWholeBackupSeries(t *testing.T) {
	a := testApp()
	a.open("US:NVDA", "1m")
	a.post = func(fn func()) { fn() }
	f := a.share
	backup := &desktopFallbackFixture{cancel: f.stop, bars: gapFixtureBars(3)}
	v := v3ChartFeed{owner: v3feed.UnavailableLocalOwner(), fallback: backup}
	f.feed = v
	a.bars = []market.Bar{{T: 1, O: 1, H: 1, L: 1, C: 1}}
	f.v3Bars = a.bars
	a.feed(f.ctx, f, v, "US:NVDA", "1m", false)
	if !f.v3Fallback || f.feed != backup || a.v3SnapshotChart() || a.err != "" ||
		len(a.bars) != len(backup.bars) || a.bars[0].T != backup.bars[0].T ||
		len(f.v3Bars) != 0 || a.streamSource != fallbackSourceLabel("fixture backup") {
		t.Fatalf("fallback did not replace chart: %v %v %v", f.v3Fallback, a.err, a.bars)
	}
}

func TestNativeETHDoesNotLoadRegularCache(t *testing.T) {
	v := v3ChartFeed{owner: v3feed.UnavailableLocalOwner(), extended: true, fallback: market.Yahoo{}}
	for _, iv := range []string{"1m", "5m", "4h"} {
		if !nativeDesktopSessionUnsupported(v, "US:SOXS", iv) {
			t.Fatal("ETH chart admitted regular cache", iv)
		}
	}
	if nativeDesktopSessionUnsupported(v, "US:SOXS", "1d") || nativeDesktopSessionUnsupported(v, "HKEX:00700", "1m") {
		t.Fatal("unrelated route rejected")
	}
	a := testApp()
	if err := a.loadV3ChartSnapshot(context.Background(), nil, v, "US:SOXS", "1m"); err != errNativeDesktopETH {
		t.Fatal("unsupported session did not fail before touching owner", err)
	}
}

func TestNativeNonemptyMinuteCacheCanBeStale(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, newYork)
	v := v3ChartFeed{owner: v3feed.UnavailableLocalOwner(), fallback: market.Yahoo{}}
	s := &v3ChartSession{rawMinute: true, prior: v3feed.Checkpoint{Bars: []v3feed.Observation{{Bar: v3feed.Bar{OpenAt: now.Add(-10 * time.Minute).UnixMilli()}}}}}
	if !nativeDesktopMinuteStale(v, "US:SOXS", s, now) {
		t.Fatal("nonempty but stale cache admitted")
	}
	if nativeDesktopMinuteStale(v, "US:SOXS", s, now.Add(8*time.Hour)) {
		t.Fatal("closed session rejected")
	}
	s.prior.Bars[0].Bar.OpenAt = now.Add(-time.Minute).UnixMilli()
	if nativeDesktopMinuteStale(v, "US:SOXS", s, now) {
		t.Fatal("fresh cache rejected")
	}
}

func TestETHFallbackUsesFreshChartPriceNotDailyQuote(t *testing.T) {
	a := testApp()
	a.set.HubOff, a.set.HubV2, a.set.StocksETH = false, false, true
	a.open("US:TSLL", "1m")
	now := time.Now()
	a.share.v3Fallback = true
	a.share.feed = market.Yahoo{}
	a.stream = live
	a.loading = false
	a.err = ""
	a.streamReceivedAt = now
	a.streamSource = fallbackSourceLabel("Yahoo Finance")
	a.bars = []market.Bar{{T: now.Truncate(time.Minute).UnixMilli(), C: 8.51}}
	a.v3FallbackQuotes = map[string]fallbackDisplayQuote{"US:TSLL": {ticker: market.Ticker{Symbol: "US:TSLL", Last: 8.66, Open: 8.84}, received: now, source: "Yahoo Finance"}}
	if q, ok := a.displayQuote("US:TSLL"); !ok || q.Last != 8.51 || q.Open != 0 {
		t.Fatal(q, ok)
	}
	if _, ok := a.fallbackChartDisplay("US:TSLL", now.Add(time.Minute)); ok {
		t.Fatal("expired stream displayed as fresh")
	}
}


func TestNativeFallbackProbeRejectsStaleRegularHistory(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 15, 0, 0, newYork)
	feed := &desktopFallbackFixture{bars: []market.Bar{{T: now.Add(-10*time.Minute).UnixMilli(), C: 100}}}
	if nativeFallbackReady(context.Background(), feed, "US:AAPL", "1m", now) {
		t.Fatal("stale history recovered")
	}
	feed.bars[0].T = now.Add(-time.Minute).UnixMilli()
	if !nativeFallbackReady(context.Background(), feed, "US:AAPL", "1m", now) {
		t.Fatal("fresh history rejected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if nativeFallbackReady(ctx, feed, "US:AAPL", "1m", now) {
		t.Fatal("canceled chart recovered")
	}
}

func TestNativeQuoteLeaseDoesNotExpireAfter32Renewals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	runNativeQuoteSessionsWithWait(ctx, func() liveSessionEnd {
		calls++
		if calls == 40 {
			cancel()
		}
		return liveRenew
	}, func(ctx context.Context, _ time.Duration) bool {
		return ctx.Err() == nil
	})
	if calls != 40 {
		t.Fatal(calls)
	}
}
