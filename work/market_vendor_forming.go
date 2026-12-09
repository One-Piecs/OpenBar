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
func marketVendorFormingEligible(last market.Bar,p marketVendorForming,verifiedAt,period,now int64,eth bool)bool{
	return marketVendorFormingRejection(last,p,verifiedAt,period,now,eth)==""
}

// Keep the rejection reason in the same predicate used by the painter,
// so copied diagnostics cannot accidentally report a different policy.
func marketVendorFormingRejection(last market.Bar,p marketVendorForming,verifiedAt,period,now int64,eth bool)string{
	b:=p.bar
	switch {
	case period<=0 || !validVendorClosed(b):return "INVALID_OHLCV"
	case b.T<last.T:return "OLDER_BUCKET"
	case b.T>last.T+period:return "MISSING_BUCKET"
	case now<b.T||now>=b.T+period:return "BUCKET_NOT_FORMING"
	case p.at<b.T||p.at>=b.T+period||p.at>now+2_000:return "RECEIPT_OUTSIDE_BUCKET"
	}
	switch strings.ToLower(b.Session){
	case "intraday":
	case "pre","post","overnight":if !eth{return "SESSION_FILTER"}
	default:return "UNKNOWN_SESSION"
	}
	if b.T>last.T{
		if b.T==last.T+period{return ""}
		return "UNALIGNED_BUCKET"
	}
	if !strings.EqualFold(b.Session,last.Session){return "SESSION_MISMATCH"}
	// Only a flat zero-volume seed is a possible carry-forward placeholder.
	// Keep non-flat vendor ranges protected even if volume happens to be zero.
	if last.V==0&&last.O==last.H&&last.O==last.L&&last.O==last.C&&b.V>0&&p.at>verifiedAt{return ""}
	if b.O!=last.O{return "OPEN_MISMATCH"}
	if b.H<last.H||b.L>last.L{return "RANGE_SHRINK"}
	// HTTP and aggregation volumes have no proven common trade cut.
	if p.at>verifiedAt||b.V>last.V{return ""}
	return "VENDOR_CUT"
}

func marketVendorFormingDisplayRejection(last market.Bar,p *marketVendorForming,closedThrough,verifiedAt,period,now int64,eth bool)string{
	if p==nil{return "NO_LIVE_CANDLE"}
	if p.bar.T<=closedThrough{return "CLOSED_BUCKET"}
	return marketVendorFormingRejection(last,*p,verifiedAt,period,now,eth)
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
