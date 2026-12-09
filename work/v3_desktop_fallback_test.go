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
