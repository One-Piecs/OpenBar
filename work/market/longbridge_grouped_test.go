package market

import (
	"context"
	"slices"
	"testing"
	"time"
)

type groupedLongbridgeReader struct {
	rows  []Bar
	calls int
}

func (f *groupedLongbridgeReader) Klines(_ context.Context, _, period string, end int64, limit int) ([]Bar, error) {
	f.calls++
	if period != "1m" && period != "1d" {
		panic("unexpected source interval: " + period)
	}
	rows := f.rows
	if end != 0 {
		i := 0
		for i < len(rows) && rows[i].T <= end {
			i++
		}
		rows = rows[:i]
	}
	return slices.Clone(rows[max(0, len(rows)-limit):]), nil
}

func TestLongbridgeGroupedHistoryUsesSharedV2SessionAlignment(t *testing.T) {
	at := time.Date(2026, 12, 9, 9, 30, 0, 0, newYork).UnixMilli()
	var rows []Bar
	for i := range 21 {
		p := float64(100 + i)
		rows = append(rows, Bar{T: at + int64(i)*60_000, O: p, H: p + 1, L: p - 1, C: p, V: 1})
	}
	f := &groupedLongbridgeReader{rows: rows}
	got, err := LongbridgeGroupedKlines(context.Background(), f, "US:AAPL", "7m", 0, 10, 3000)
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	for i, b := range got {
		if b.T != at+int64(i)*420_000 || b.O != float64(100+i*7) || b.C != float64(106+i*7) || b.V != 7 {
			t.Fatal(i, b)
		}
	}
}

func TestLongbridgeGroupedHistoryBoundsNativeSourcePages(t *testing.T) {
	at := time.Date(2026, 12, 9, 9, 30, 0, 0, newYork).UnixMilli()
	var rows []Bar
	for i := range 4000 {
		rows = append(rows, Bar{T: at + int64(i)*60_000, O: 100, H: 100, L: 100, C: 100, V: 1})
	}
	f := &groupedLongbridgeReader{rows: rows}
	if _, err := LongbridgeGroupedKlines(context.Background(), f, "US:AAPL", "12h", 0, 1000, 3000); err != nil || f.calls > 3 {
		t.Fatal(f.calls, err)
	}
}
