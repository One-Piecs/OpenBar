package market

import (
	"math"
	"testing"
)

func TestEstimateExecution(t *testing.T) {
	book := OrderBook{
		Bids: []DepthLevel{{Price: 99, Qty: 1}, {Price: 98, Qty: 3}},
		Asks: []DepthLevel{{Price: 101, Qty: 2}, {Price: 103, Qty: 2}},
	}
	for _, tc := range []struct {
		name                           string
		qty                            float64
		buy                            bool
		filled, vwap, midBps, touchBps float64
		levels                         int
		complete                       bool
	}{
		{"buy at touch", 1, true, 1, 101, 100, 0, 1, true},
		{"buy sweep", 3, true, 3, 305.0 / 3, (305.0/3 - 100) * 100, (305.0/3 - 101) / 101 * 10000, 2, true},
		{"sell sweep", 2, false, 2, 98.5, 150, .5 / 99 * 10000, 2, true},
		{"exact depth", 4, true, 4, 102, 200, 1.0 / 101 * 10000, 2, true},
		{"partial buy", 5, true, 4, 102, 200, 1.0 / 101 * 10000, 2, false},
		{"partial sell", 5, false, 4, 98.25, 175, .75 / 99 * 10000, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ok := book.EstimateExecution(tc.qty, tc.buy)
			if !ok || r.Requested != tc.qty || r.Filled != tc.filled || r.Levels != tc.levels || r.Complete != tc.complete ||
				math.Abs(r.VWAP-tc.vwap) > 1e-10 || math.Abs(r.MidBps-tc.midBps) > 1e-9 || math.Abs(r.TouchBps-tc.touchBps) > 1e-9 {
				t.Fatalf("estimate %+v ok=%v, want %+v", r, ok, tc)
			}
		})
	}
	// Cumulative Total is not consumed; only marginal liquidity is used.
	book.Asks[0].Total, book.Asks[1].Total = 1e9, 2e9
	if r, ok := book.EstimateExecution(5, true); !ok || r.Complete || r.Filled != 4 {
		t.Fatalf("used cumulative quantity: %+v, %v", r, ok)
	}
}

func TestEstimateExecutionRejectsInvalid(t *testing.T) {
	good := OrderBook{Bids: []DepthLevel{{Price: 99, Qty: 1}}, Asks: []DepthLevel{{Price: 101, Qty: 1}}}
	for _, q := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, ok := good.EstimateExecution(q, true); ok {
			t.Errorf("accepted quantity %g", q)
		}
	}
	for _, tc := range []struct {
		name string
		asks []DepthLevel
	}{
		{"missing", nil},
		{"crossed", []DepthLevel{{Price: 98, Qty: 1}}},
		{"locked", []DepthLevel{{Price: 99, Qty: 1}}},
		{"bad price", []DepthLevel{{Price: math.NaN(), Qty: 1}}},
		{"bad quantity", []DepthLevel{{Price: 101, Qty: math.Inf(1)}}},
		{"negative quantity", []DepthLevel{{Price: 101, Qty: -1}}},
		{"zero quantity", []DepthLevel{{Price: 101, Qty: 0}}},
		{"unordered", []DepthLevel{{Price: 102, Qty: 1}, {Price: 101, Qty: 1}}},
		{"duplicate", []DepthLevel{{Price: 101, Qty: 1}, {Price: 101, Qty: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := good
			b.Asks = tc.asks
			for _, buy := range []bool{true, false} {
				if _, ok := b.EstimateExecution(1, buy); ok {
					t.Fatal("accepted invalid book")
				}
			}
		})
	}
}

func TestEstimateExecutionFloatingPointBoundary(t *testing.T) {
	book := OrderBook{Bids: []DepthLevel{{Price: 99, Qty: 1}}, Asks: []DepthLevel{{Price: 101, Qty: 0.1}, {Price: 102, Qty: 0.2}, {Price: 103, Qty: 0.3}}}
	if r, ok := book.EstimateExecution(0.6, true); !ok || !r.Complete {
		t.Fatalf("rounding prevented exact depth fill: %+v, %v", r, ok)
	}
	book.Asks = []DepthLevel{{Price: 101, Qty: 1e12}}
	if r, ok := book.EstimateExecution(1e12+0.5, true); !ok || r.Complete {
		t.Fatalf("mistook materially missing depth for rounding: %+v, %v", r, ok)
	}
}
