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
	if _, ok := a.quotes[sym]; ok {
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
