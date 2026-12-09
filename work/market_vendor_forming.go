package main

import (
	"context"
	"strings"

	"candle/market"
)

type marketVendorForming struct {
	bar market.Bar
	at int64 // local stream receipt time, not exchange event time
}

// Display only: an actual Hub forming row may replace the current bucket
// or occupy the immediately following bucket. Never invent a gap or trade.
 // Compare cumulative contents before local receipt time.
func marketVendorFormingEligible(last market.Bar,p marketVendorForming,verifiedAt,period,now int64,eth bool)bool{
	b:=p.bar
	if period<=0||b.T<last.T||b.T>last.T+period||now<b.T||now>=b.T+period||
		p.at<b.T||p.at>=b.T+period||p.at>now+2_000||
		!validVendorClosed(b){return false}
	switch strings.ToLower(b.Session){
	case "intraday":
	case "pre","post","overnight":if !eth{return false}
	default:return false
	}
	if b.T>last.T{return b.T==last.T+period}
	if !strings.EqualFold(b.Session,last.Session){return false}
	// A zero-volume vendor bucket has not established a traded open.
	// A complete, positive-volume Hub row observed after the vendor cut
	// may establish its provisional OHLCV, even when the first trade is
	// outside the placeholder's range. Never synthesize it from a quote.
	if last.V==0&&b.V>0&&p.at>verifiedAt{return true}
	if b.O!=last.O||b.H<last.H||b.L>last.L{return false}
	// Official HTTP and the Hub aggregation do not share a proven trade
	// cut. Their cumulative volumes are not a safe cross-source clock.
	// A compatible live frame after the vendor request cut must not be
	// held back by a smaller provisional V (including price-only trades).
	// Older observations still require positive cumulative progress.
	return p.at>verifiedAt||b.V>last.V
}

// Keep only one provisional row per provider generation, and coalesce
// redraw requests independently from the authoritative recovery worker.
func(a *application)publishVendorForming(ctx context.Context,f *sharedFeed,e *marketSourceEpoch,b market.Bar,at int64){
	if ctx.Err()!=nil||f.marketSource.Load()!=e{return}
	// Publish immutable data immediately, not after unrelated queued UI
	// work. The painter pins one pointer-derived sequence for its pass.
	// The UI queue is only a coalesced repaint notification.
	if b.T==0{
		e.vendorForming.Store(nil)
	}else{
		p:=&marketVendorForming{bar:b,at:at}
		for{
			old:=e.vendorForming.Load()
			if old!=nil&&(b.T<old.bar.T||at<old.at){return}
			if e.vendorForming.CompareAndSwap(old,p){break}
		}
	}
	if e.vendorFormingPaint.CompareAndSwap(false,true){
		a.post(func(){e.vendorFormingPaint.Store(false)})
	}
}
