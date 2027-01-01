package market

import "math"

// ExecutionEstimate is a hypothetical immediate sweep of the visible book.
// Filled and Requested are in base-asset units; VWAP is for Filled only.
// MidBps includes half the spread and book impact; TouchBps measures the
// additional cost beyond the best executable quote. Neither includes fees.
type ExecutionEstimate struct {
	Requested, Filled, VWAP, MidBps, TouchBps float64
	Levels                                    int
	Complete                                  bool
}

// EstimateExecution sweeps asks for buys or bids for sells. It does not
// place an order, round to exchange lots or extrapolate beyond the snapshot.
// Both sides must be present, finite, correctly ordered and uncrossed.
func (b OrderBook) EstimateExecution(qty float64, buy bool) (ExecutionEstimate, bool) {
	positive := func(v float64) bool { return v > 0 && !math.IsInf(v, 0) }
	valid := func(side []DepthLevel, asc bool) bool {
		for i, l := range side {
			if !positive(l.Price) || !positive(l.Qty) ||
				i > 0 && ((asc && l.Price <= side[i-1].Price) || (!asc && l.Price >= side[i-1].Price)) {
				return false
			}
		}
		return len(side) > 0
	}
	if !positive(qty) || !valid(b.Asks, true) || !valid(b.Bids, false) || b.Bids[0].Price >= b.Asks[0].Price {
		return ExecutionEstimate{}, false
	}
	mid := b.Bids[0].Price/2 + b.Asks[0].Price/2
	side, sign := b.Bids, -1.0
	if buy {
		side, sign = b.Asks, 1
	}
	r := ExecutionEstimate{Requested: qty}
	remaining, notional := qty, 0.0
	for _, l := range side {
		take := min(remaining, l.Qty)
		notional += take * l.Price
		r.Filled += take
		r.Levels++
		remaining -= take
		if remaining <= 0 {
			break
		}
	}
	if !positive(r.Filled) || !positive(notional) {
		return ExecutionEstimate{}, false
	}
	r.VWAP = notional / r.Filled
	r.MidBps = sign * (r.VWAP - mid) / mid * 10000
	r.TouchBps = sign * (r.VWAP - side[0].Price) / side[0].Price * 10000
	if !positive(r.VWAP) || math.IsNaN(r.MidBps) || math.IsInf(r.MidBps, 0) || math.IsNaN(r.TouchBps) || math.IsInf(r.TouchBps, 0) {
		return ExecutionEstimate{}, false
	}
	// Tolerate only floating point summation error, not missing depth.
	r.Complete = remaining <= min(qty*1e-12, float64(r.Levels)*(qty-math.Nextafter(qty, 0)))
	return r, true
}
