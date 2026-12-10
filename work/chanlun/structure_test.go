package chanlun

import (
	"candle/market"
	"testing"
)

// Fixtures from trend-workbench's chan and chan-centers tests.
func chanTestLegs(values ...float64) []Leg {
	var out []Leg
	for i := 1; i < len(values); i++ {
		a, b := Point{(i - 1) * 5, values[i-1]}, Point{i * 5, values[i]}
		r := Range{a, b}
		if a.Price > b.Price {
			r = Range{b, a}
		}
		out = append(out, Leg{a, b, r, (i + 1) * 5, true})
	}
	return out
}
func TestChanSegmentConfirmation(t *testing.T) {
	for _, tc := range []struct {
		pens  []Leg
		known int
	}{
		{chanTestLegs(10, 20, 15, 25, 18, 23, 14), 35},
		{chanTestLegs(10, 18, 14, 25, 21, 23, 19, 22, 16, 20, 17, 24), 60},
	} {
		got := Segments(tc.pens)
		if len(got) == 0 || !got[0].Confirmed || got[0].To.Price != 25 || got[0].Known != tc.known {
			t.Fatalf("segments %+v", got)
		}
		early := Segments(tc.pens[:len(tc.pens)-1])
		if len(early) > 0 && early[0].Confirmed {
			t.Fatalf("premature turn %+v", early[0])
		}
	}
}
func TestChanZonesRetest(t *testing.T) {
	got := Zones(chanTestLegs(1, 30, 10, 25, 15, 40, 30, 50, 35))
	if len(got) != 2 || got[0].Low != 10 || got[0].High != 25 || got[0].Last != 25 || got[0].Candidate == nil || got[0].Candidate.Index != 30 || got[1].Broken {
		t.Fatalf("zones %+v", got)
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
		got := Analyze(bars, tc.old)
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


func TestChanConfirmedRunBoundaries(t *testing.T) {
	// Each side alone has only two pens, so joining over the boundary
	// would manufacture a center and possibly a segment.
	for _, kind := range []string{"provisional", "disconnected", "same-direction", "bad-range", "future-order"} {
		t.Run(kind,func(t *testing.T){
			lines := chanTestLegs(10,20,12,22,14,24)
			switch kind {
			case "provisional": lines[2].Confirmed=false
			case "disconnected": lines[2].From.Price=11; lines[2].Span.Low=lines[2].From
			case "same-direction": lines[2].From,lines[2].To=lines[2].To,lines[2].From
			case "bad-range": lines[2].Span.Low.Price=30
			case "future-order": lines[2].Known=lines[1].Known-1
			}
			for _, z := range Zones(lines) {
				if z.First < lines[2].From.Index && z.Last > lines[2].To.Index {
					t.Fatalf("zone crossed invalid constituent: %+v", z)
				}
			}
		})
	}
	lines := chanTestLegs(10,20,12,22,14,24,16,26)
	lines[3].Confirmed=false
	zones := Zones(lines)
	if len(zones)!=2 || zones[0].First!=0 || zones[0].Last!=15 || zones[1].First!=20 || zones[0].Broken {
		t.Fatalf("valid runs lost or gap treated as price breakout: %+v",zones)
	}
}
