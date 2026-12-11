package main

import (
	"candle/market"
	"testing"
	"time"
)

// Fixtures from trend-workbench's chan and chan-centers tests.
func chanTestLegs(values ...float64) []chanLeg {
	var out []chanLeg
	for i := 1; i < len(values); i++ {
		a, b := chanPoint{Index: (i - 1) * 5, Price: values[i-1]}, chanPoint{Index: i * 5, Price: values[i]}
		r := chanRange{Low: a, High: b}
		if a.Price > b.Price {
			r = chanRange{Low: b, High: a}
		}
		out = append(out, chanLeg{From: a, To: b, Span: r, Known: (i + 1) * 5, Confirmed: true})
	}
	return out
}
func TestChanSegmentConfirmation(t *testing.T) {
	for _, tc := range []struct {
		pens  []chanLeg
		known int
	}{
		{chanTestLegs(10, 20, 15, 25, 18, 23, 14), 35},
		{chanTestLegs(10, 18, 14, 25, 21, 23, 19, 22, 16, 20, 17, 24), 60},
	} {
		got := chanSegments(tc.pens)
		if len(got) == 0 || !got[0].Confirmed || got[0].To.Price != 25 || got[0].Known != tc.known {
			t.Fatalf("segments %+v", got)
		}
		early := chanSegments(tc.pens[:len(tc.pens)-1])
		if len(early) > 0 && early[0].Confirmed {
			t.Fatalf("premature turn %+v", early[0])
		}
	}
}
func TestChanZonesRetest(t *testing.T) {
	got := chanZones(chanTestLegs(1, 30, 10, 25, 15, 40, 30, 50, 35))
	if len(got) != 2 || got[0].Low != 10 || got[0].High != 25 || got[0].Last != 25 || got[0].Candidate == nil || got[0].Candidate.Index != 30 || got[1].Broken {
		t.Fatalf("zones %+v", got)
	}
}
func TestChanChartEntry(t *testing.T) {
	a := withIndicators(forkChanKind)
	prices := []float64{20, 18, 15, 12, 10, 12, 14, 16, 20, 18, 17, 19, 22, 20, 18, 16, 13, 10, 8, 10, 12, 14, 17, 21, 24, 22, 20}
	a.bars = nil
	a.interval = "1m"
	for i, v := range prices {
		a.bars = append(a.bars, market.Bar{T: int64(i+1) * 60000, O: v, C: v, L: v - .1, H: v + .1})
	}
	ind := &a.indicators[0]
	tt := newTester(a, true)
	tt.Frame()
	got := a.seriesFor(ind).structure
	if len(got.Pens) != 3 || got.Pens[0].From.Index != 4 || got.Pens[0].To.Index != 12 || got.Pens[0].Known != 19 || got.Pens[2].Confirmed {
		t.Fatalf("pens %+v", got.Pens)
	}
	a.bars[len(a.bars)-1].T = time.Now().UnixMilli()
	if s := a.seriesFor(ind); s.n != len(prices)-1 {
		t.Fatal("forming bar entered Chan analysis")
	}
}

// Endpoints and confirmation bars from trend-workbench 3e3463b on the same OHLC series.
func TestChanReferenceHistory(t *testing.T) {
	seed := uint32(42)
	next := func() int { seed = seed*1664525 + 1013904223; return int(seed >> 8) }
	bars := make([]market.Bar, 2400)
	price := 3000.
	for i := range bars {
		open := price
		price += float64(next()%31 - 15)
		bars[i] = market.Bar{T: int64(i + 1), O: open, C: price, H: max(open, price) + float64(next()%7), L: min(open, price) - float64(next()%7), V: 100}
	}
	for _, tc := range []struct {
		old         bool
		pens, zones int
		ends, known []int
	}{
		{false, 191, 2, []int{185, 207, 288, 334, 374, 498, 637, 792, 2192, 2263, 2333}, []int{218, 252, 326, 368, 412, 537, 724, 1004, 2234, 2307, 2399}},
		{true, 161, 1, []int{374, 498, 625, 792, 2192, 2263, 2333}, []int{478, 537, 691, 1004, 2254, 2307, 2399}},
	} {
		got := analyzeChan(bars, tc.old)
		if len(got.Pivots) != 696 || len(got.Pens) != tc.pens || len(got.Segments) != len(tc.ends) || len(got.SegmentZones) != tc.zones {
			t.Fatalf("old=%v counts %d %d %d %d", tc.old, len(got.Pivots), len(got.Pens), len(got.Segments), len(got.SegmentZones))
		}
		for i, s := range got.Segments {
			if s.To.Index != tc.ends[i] || s.Known != tc.known[i] || s.Confirmed != (i < len(tc.ends)-1) {
				t.Fatalf("old=%v segment %d: %+v", tc.old, i, s)
			}
		}
	}
}
