package market

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type boundaryHistoryProbe struct {
	ChartFeed
	source ChartSource
	symbol, interval string
	end int64
	limit int
	rows []Bar
	err error
	ordinaryCalls int
}

func (p *boundaryHistoryProbe) ChartKlinesAt(_ context.Context, symbol, interval string, end int64, limit int, source ChartSource) ([]Bar, error) {
	p.source, p.symbol, p.interval, p.end, p.limit = source, symbol, interval, end, limit
	return p.rows, p.err
}

func (p *boundaryHistoryProbe) Klines(context.Context, string, string, int64, int) ([]Bar, error) {
	p.ordinaryCalls++
	return []Bar{{T: 99}}, nil
}

func TestMarketPinnedHistoryNeverFallsBack(t *testing.T) {
	p := &boundaryHistoryProbe{rows: []Bar{{T: 1, O: 10, H: 12, L: 9, C: 11, V: 20, Session: "Pre"}}}
	var feed Feed = PinnedHistory{ChartFeed: p, Source: ChartHub}
	got, err := feed.Klines(context.Background(), "US:AAPL", "1h", 42, 2200)
	if err != nil || !reflect.DeepEqual(got, p.rows) || p.source != ChartHub || p.symbol != "US:AAPL" || p.interval != "1h" || p.end != 42 || p.limit != 2200 || p.ordinaryCalls != 0 {
		t.Fatalf("pinned page changed request or rows: %+v, %v", p, err)
	}
	p.rows, p.err = nil, errors.New("unavailable")
	got, err = feed.Klines(context.Background(), "US:AAPL", "1d", 0, 2200)
	if !errors.Is(err, p.err) || len(got) != 0 || p.ordinaryCalls != 0 {
		t.Fatal("pinned history silently fell back after failure")
	}
}

func TestMarketChartAdjustmentCopyPreservesOriginal(t *testing.T) {
	var original ChartFeed = Longbridge{Session: "all"}
	adjusted := original.WithChartAdjustment("forward")
	if original.ChartAdjustment("US:AAPL", "1m") != "none" ||
		adjusted.ChartAdjustment("US:AAPL", "1m") != "forward" ||
		adjusted.(Longbridge).Session != "all" {
		t.Fatal("analysis adjustment mutated the primary chart policy")
	}
}

func TestMarketWatermarkOverflowFailsClosed(t *testing.T) {
	var w BarWatermark
	w.Mark(1)
	cut := w.Version()
	for i := int64(2); i <= 2049; i++ {
		w.Mark(i)
	}
	if got := w.Safe([]Bar{{T: 1}, {T: 2049}}, cut); len(got) != 0 {
		t.Fatal("evicted revisions allowed an older response to overwrite bars")
	}
	cut = w.Version()
	w.Mark(2049)
	rows := []Bar{{T: 2048}, {T: 2049}}
	if got := w.Safe(rows, cut); !reflect.DeepEqual(got, rows[:1]) {
		t.Fatalf("new recovery watermark failed: %v", got)
	}
}

func TestMarketIntegrityUnknownRemainsConservative(t *testing.T) {
	var state CandleIntegrity
	state.Note(CandleIntegrityNotice{Unknown: true, Times: []int64{60_000}})
	state.Verify([]Bar{{T: 60_000, O: 10, H: 12, L: 9, C: 11, V: 20}}, state.Version(), 300_000, 60_000)
	if !state.Uncertain() {
		t.Fatal("unknown gap was cleared by a single verified row")
	}
}
