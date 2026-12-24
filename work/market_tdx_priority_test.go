package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"candle/market"
)

func TestAShareQuoteGroupsKeepExplicitProviderAwayFromHongKong(t *testing.T) {
	a := testApp()
	a.applyAShareSource(market.AShareTDX)
	ids := []string{"HKEX:00700", "SSE:600519", "SZSE:000001"}
	groups := a.feedGroups(ids)
	if len(groups) != 2 {
		t.Fatalf("expected mainland and Hong Kong quote groups, got %v", groups)
	}
	for _, group := range groups {
		switch f := a.feedOf(group[0]).(type) {
		case market.Eastmoney:
			if f.AShareSource != market.AShareTDX || !slices.Equal(group, ids[1:]) {
				t.Fatalf("TDX quote group: %v with %q", group, f.AShareSource)
			}
		case market.Longbridge:
			if !slices.Equal(group, ids[:1]) {
				t.Fatalf("Longbridge quote group: %v", group)
			}
		default:
			t.Fatalf("unexpected quote feed %T", f)
		}
	}
}

func TestAShareTDXCacheCandidatesAndPinnedHistory(t *testing.T) {
	const symbol = "SSE:600519"
	feed := market.Longbridge{Fallback: market.Eastmoney{TDX: "127.0.0.1:1", HTTP: offlineHTTP}, Adjust: "forward"}
	providers := func(interval string) []string {
		ids := chartSQLiteCandidates(feed, symbol, interval)
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = id.Provider
		}
		return names
	}
	if got := providers("1m"); !slices.Equal(got, []string{"LongbridgeHub", "TDX", "Eastmoney", "Tencent"}) {
		t.Fatalf("minute preview priorities = %v", got)
	}
	if got := providers("1d"); !slices.Equal(got, []string{"LongbridgeHub", "Eastmoney", "Tencent"}) {
		t.Fatalf("forward-adjusted daily preview priorities = %v", got)
	}

	tdx, ok := chartSQLiteIdentity(feed, symbol, "1m", market.ChartTDX)
	if !ok || tdx.Provider != "TDX" || tdx.Adjustment != "none" {
		t.Fatalf("TDX identity = %+v, supported = %v", tdx, ok)
	}
	if id, ok := chartSQLiteIdentity(feed, symbol, "1d", market.ChartTDX); ok {
		t.Fatalf("adjusted TDX identity = %+v", id)
	}
	east, ok := chartSQLiteIdentity(feed, symbol, "1m", market.ChartFallback)
	if !ok || east.Provider != "Eastmoney" || east.Schema != "bar-v2" {
		t.Fatalf("Eastmoney identity = %+v, supported = %v", east, ok)
	}

	ctx := context.Background()
	store, err := openSQLiteKlineStore(filepath.Join(t.TempDir(), "market-data.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	bars := sqliteTestBars(4)
	from, to := bars[0].T, bars[len(bars)-1].T
	legacy := east
	legacy.Schema = "bar-v1"
	if err := store.upsert(ctx, legacy, bars, cacheVerified, from, to); err != nil {
		t.Fatal(err)
	}
	for _, id := range []sqliteSeriesIdentity{tdx, east} {
		if got, err := store.readLatest(ctx, id, 4, true); err != nil || len(got) != 0 {
			t.Fatalf("%s reused old mixed history: %v, %v", id.Provider, got, err)
		}
	}
	if err := store.upsert(ctx, tdx, bars, cacheVerified, from, to); err != nil {
		t.Fatal(err)
	}
	epoch := &marketSourceEpoch{source: market.ChartTDX}
	got, err := marketHistoryPage(ctx, feed, symbol, "1m", to, len(bars), epoch, store)
	if err != nil || !slices.Equal(got, bars) {
		t.Fatalf("TDX pinned history = %v, %v", got, err)
	}
}
