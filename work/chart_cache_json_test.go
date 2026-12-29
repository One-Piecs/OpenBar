package main

import (
	"context"
	"slices"
	"testing"

	"candle/market"
)

func jsonChartTestApp(t *testing.T, watch ...string) *application {
	t.Helper()
	a := testApp()
	a.set.KlineCacheSQLite = false
	a.icons.dir = t.TempDir()
	a.set.Watch = watch
	a.syncKlinePolicy()
	return a
}

func TestJSONChartKlineKeyRoundTripsSQLiteIdentity(t *testing.T) {
	id := sqliteTestIdentity()
	if got := sqliteIdentity(jsonChartKlineKey(id)); got != id {
		t.Fatalf("round-trip identity = %+v, want %+v", got, id)
	}
}

func TestJSONChartKlineStorePersistsAndSeparatesSeries(t *testing.T) {
	ctx := context.Background()
	a := jsonChartTestApp(t, "US:AAPL")
	store := a.chartStore()
	if _, ok := store.(jsonChartKlineStore); !ok {
		t.Fatalf("chart store = %T, want JSON on iOS/SQLite-off path", store)
	}
	id := sqliteTestIdentity()
	bars := sqliteTestBars(20)
	if err := store.upsert(ctx, id, bars, cacheVerified, bars[0].T, bars[len(bars)-1].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(ctx, id, 5, true); err != nil || len(got) != 5 || got[0].T != bars[15].T || got[4].C != bars[19].C {
		t.Fatalf("latest=%+v err=%v", got, err)
	}
	if got, err := store.readBefore(ctx, id, bars[10].T, 3, true); err != nil || len(got) != 3 || got[2].T != bars[9].T {
		t.Fatalf("before=%+v err=%v", got, err)
	}
	other := id
	other.Provider = "Yahoo"
	if got, err := store.readLatest(ctx, other, 5, true); err != nil || len(got) != 0 {
		t.Fatalf("cross-provider read=%+v err=%v", got, err)
	}
	sibling := id
	sibling.Interval = "5m"
	if got, err := store.readLatest(ctx, sibling, 5, true); err != nil || len(got) != 0 {
		t.Fatalf("cross-interval read=%+v err=%v", got, err)
	}
	unwatched := id
	unwatched.Symbol = "US:MSFT"
	if err := store.upsert(ctx, unwatched, bars, cacheVerified, bars[0].T, bars[len(bars)-1].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(ctx, unwatched, 5, true); err != nil || len(got) != 0 {
		t.Fatalf("unwatched symbol persisted: %+v err=%v", got, err)
	}

	reopened := jsonChartTestApp(t, "US:AAPL")
	reopened.icons.dir = a.icons.dir
	reopened.syncKlinePolicy()
	if got, err := reopened.chartStore().readLatest(ctx, id, 20, true); err != nil || len(got) != len(bars) {
		t.Fatalf("reopen=%d err=%v", len(got), err)
	}
}

func TestJSONChartKlineStoreDoesNotPromotePendingCoverage(t *testing.T) {
	ctx := context.Background()
	store := jsonChartTestApp(t, "US:AAPL").chartStore()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(3)
	if err := store.upsert(ctx, id, bars, cachePending, bars[0].T, bars[2].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(ctx, id, 3, true); err != nil || len(got) != 0 {
		t.Fatalf("pending appeared verified: %+v err=%v", got, err)
	}
	if got, err := store.readLatest(ctx, id, 3, false); err != nil || len(got) != 3 {
		t.Fatalf("pending preview=%d err=%v", len(got), err)
	}
	if err := store.upsert(ctx, id, bars, cacheVerified, bars[0].T, bars[2].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(ctx, id, 3, true); err != nil || len(got) != 3 {
		t.Fatalf("verified rows missing: %+v err=%v", got, err)
	}
}

func TestJSONChartKlineStoreRejectsInvalidBarsAtomically(t *testing.T) {
	ctx := context.Background()
	store := jsonChartTestApp(t, "US:AAPL").chartStore()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(2)
	bars[1].H = bars[1].L - 2
	if err := store.upsert(ctx, id, bars, cacheVerified, bars[0].T, bars[1].T); err == nil {
		t.Fatal("invalid OHLC accepted")
	}
	if got, err := store.readLatest(ctx, id, 2, false); err != nil || len(got) != 0 {
		t.Fatalf("partial invalid write: %+v err=%v", got, err)
	}
}

func TestJSONChartKlineStoreServesPinnedHistoryPage(t *testing.T) {
	const symbol = "SSE:600519"
	a := jsonChartTestApp(t, symbol)
	feed := market.Longbridge{Fallback: market.Eastmoney{TDX: "127.0.0.1:1", HTTP: offlineHTTP}, Adjust: "forward"}
	id, ok := chartSQLiteIdentity(feed, symbol, "1m", market.ChartTDX)
	if !ok {
		t.Fatal("missing TDX cache identity")
	}
	bars := sqliteTestBars(4)
	store := a.chartStore()
	if err := store.upsert(t.Context(), id, bars, cacheVerified, bars[0].T, bars[len(bars)-1].T); err != nil {
		t.Fatal(err)
	}
	epoch := &marketSourceEpoch{source: market.ChartTDX}
	got, err := marketHistoryPage(t.Context(), feed, symbol, "1m", bars[len(bars)-1].T, len(bars), epoch, store)
	if err != nil || !slices.Equal(got, bars) {
		t.Fatalf("JSON chart history = %v, %v", got, err)
	}
	empty := jsonChartTestApp(t, symbol)
	if rows, err := empty.chartStore().readLatest(t.Context(), id, 4, true); err != nil || len(rows) != 0 {
		t.Fatalf("fresh cache rows=%d err=%v", len(rows), err)
	}
}
