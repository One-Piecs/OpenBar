package main

import (
	"context"

	"candle/market"
)

// Keep the application call sites stable; all provisional projection rules
// are provider data policy, while the UI owns coalesced repaint requests.
type marketVendorForming = market.VendorForming

const maxVendorVisualBuckets = market.MaxVendorVisualBuckets

var nextVendorForming = market.NextVendorForming
var marketVendorFormingEligible = market.VendorFormingEligible
var marketVendorFormingRejection = market.VendorFormingRejection
var marketVendorFormingDisplayRejection = market.VendorFormingDisplayRejection
var marketVendorVisualBars = market.VendorVisualBars

// Keep a bounded provisional chain per provider generation, and coalesce
// redraw requests independently from the authoritative recovery worker.
func (a *application) publishVendorForming(ctx context.Context, f *sharedFeed, e *marketSourceEpoch, b market.Bar, at int64, orders ...market.CandleStreamOrder) {
	if ctx.Err() != nil || f.marketSource.Load() != e || !e.endpointCurrent() {
		return
	}
	// Publish immutable data immediately, not after unrelated queued UI
	// work. The painter pins one pointer-derived sequence for its pass.
	// The UI queue is only a coalesced repaint notification.
	if b.T == 0 {
		e.vendorForming.Store(nil)
	} else {
		for {
			old := e.vendorForming.Load()
			p := nextVendorForming(old, b, at, orders...)
			if p == nil {
				return
			}
			if e.vendorForming.CompareAndSwap(old, p) {
				break
			}
		}
	}
	if e.vendorFormingPaint.CompareAndSwap(false, true) {
		a.postStream("", nil, func() {
			e.vendorFormingPaint.Store(false)
			for _, cell := range f.cells {
				cell.repaintData()
			}
		})
	}
}
