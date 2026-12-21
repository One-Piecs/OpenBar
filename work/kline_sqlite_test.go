package main

import (
	"context"
	"path/filepath"
	"testing"

	"candle/market"
)

func sqliteTestIdentity() sqliteSeriesIdentity {
	return sqliteSeriesIdentity{Provider: "LongbridgeHub", Market: "us", Symbol: "US:AAPL", Interval: "1m", Adjustment: "none", Session: "intraday", Schema: "bar-v1"}
}

func sqliteTestBars(n int) []market.Bar {
	bars := make([]market.Bar, n)
	for i := range bars {
		price := float64(i + 100)
		bars[i] = market.Bar{T: int64(i+1) * 60_000, O: price, H: price + 1, L: price - 1, C: price + .5, V: 10, Buy: 2}
	}
	return bars
}

func TestSQLiteKlineStorePersistsAndSeparatesSeries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "market-data.sqlite3")
	ctx := context.Background()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(20)
	store, err := openSQLiteKlineStore(path)
	if err != nil {
		t.Fatal(err)
	}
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
	if err := store.close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openSQLiteKlineStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if got, err := reopened.readLatest(ctx, id, 20, true); err != nil || len(got) != len(bars) {
		t.Fatalf("reopen=%d err=%v", len(got), err)
	}
}

func TestSQLiteKlineStoreDoesNotPromotePendingCoverage(t *testing.T) {
	store, err := openSQLiteKlineStore(filepath.Join(t.TempDir(), "market-data.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(3)
	if err := store.upsert(t.Context(), id, bars, cachePending, bars[0].T, bars[2].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(t.Context(), id, 3, true); err != nil || len(got) != 0 {
		t.Fatalf("pending appeared verified: %+v err=%v", got, err)
	}
	if err := store.upsert(t.Context(), id, bars, cacheVerified, bars[0].T, bars[2].T); err != nil {
		t.Fatal(err)
	}
	if got, err := store.readLatest(t.Context(), id, 3, true); err != nil || len(got) != 3 {
		t.Fatalf("verified rows missing: %+v err=%v", got, err)
	}
}

func TestSQLiteKlineStoreRejectsInvalidBarsAtomically(t *testing.T) {
	store, err := openSQLiteKlineStore(filepath.Join(t.TempDir(), "market-data.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(2)
	bars[1].H = bars[1].L - 2
	if err := store.upsert(t.Context(), id, bars, cacheVerified, bars[0].T, bars[1].T); err == nil {
		t.Fatal("invalid OHLC accepted")
	}
	if got, err := store.readLatest(t.Context(), id, 2, false); err != nil || len(got) != 0 {
		t.Fatalf("partial invalid write: %+v err=%v", got, err)
	}
}

func BenchmarkSQLiteKlineStoreReadLatest(b *testing.B) {
	store, err := openSQLiteKlineStore(filepath.Join(b.TempDir(), "market-data.sqlite3"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.close()
	id := sqliteTestIdentity()
	bars := sqliteTestBars(10_000)
	if err := store.upsert(context.Background(), id, bars, cacheVerified, bars[0].T, bars[len(bars)-1].T); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := store.readLatest(context.Background(), id, 300, true); err != nil {
			b.Fatal(err)
		}
	}
}
