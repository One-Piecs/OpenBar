package main

import (
	"context"
	"slices"
	"strings"

	"candle/market"
)

type marketVendorForming struct {
	bar market.Bar
	at int64 // local stream receipt time, not exchange event time
	previous []marketVendorForming // immutable, ordered earlier actual frames
}

const maxVendorVisualBuckets=8

// Retain actual observations, not a synthetic time grid. Same-bucket
// updates share the immutable prefix; only rollover allocates a new prefix.
func nextVendorForming(old *marketVendorForming,b market.Bar,at int64)*marketVendorForming{
	if old!=nil&&(b.T<old.bar.T||at<old.at){return nil}
	p:=&marketVendorForming{bar:b,at:at}
	if old==nil{return p}
	if b.T==old.bar.T{p.previous=old.previous;return p}
	prev:=marketVendorForming{bar:old.bar,at:old.at}
	p.previous=make([]marketVendorForming,0,min(len(old.previous)+1,maxVendorVisualBuckets-1))
	p.previous=append(p.previous,old.previous[max(0,len(old.previous)-(maxVendorVisualBuckets-2)):]...)
	p.previous=append(p.previous,prev)
	return p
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

// Append only a contiguous prefix of actual observations after the canonical
// tail. An elapsed missing row can remain visible provisionally until the
// vendor catches up; an elapsed canonical row is never overwritten.
// reason describes the newest observation if it cannot be shown.
func marketVendorVisualBars(bars []market.Bar,p *marketVendorForming,closedThrough,verifiedAt,period,now int64,eth bool)([]market.Bar,bool,string){
	if len(bars)==0||p==nil{return bars,false,"NO_LIVE_CANDLE"}
	if period<=0{return bars,false,"INVALID_OHLCV"}
	base:=bars[len(bars)-1]
	out:=bars
	changed:=false
	reason:=""
	apply:=func(row marketVendorForming,newest bool){
		b:=row.bar
		if b.T<base.T{if newest{reason="OLDER_BUCKET"};return}
		if !newest&&b.T==base.T{return}
		last:=out[len(out)-1]
		checkNow:=now
		if b.T>base.T&&now>=b.T+period&&now-b.T<maxVendorVisualBuckets*period{
			// Validate the observation at the end of its own forming
			// bucket, not as a newly generated historical candle.
			checkNow=b.T+period-1
		}
		r:=marketVendorFormingDisplayRejection(last,&row,closedThrough,verifiedAt,period,checkNow,eth)
		if newest{reason=r}
		if r!=""||b==last{return}
		if !changed{out=slices.Clone(bars);changed=true}
		if b.T>last.T{out=append(out,b)}else{out[len(out)-1]=b}
	}
	for _,row:=range p.previous{apply(row,false)}
	apply(*p,true)
	return out,changed,reason
}

// Keep a bounded provisional chain per provider generation, and coalesce
// redraw requests independently from the authoritative recovery worker.
func(a *application)publishVendorForming(ctx context.Context,f *sharedFeed,e *marketSourceEpoch,b market.Bar,at int64){
	if ctx.Err()!=nil||f.marketSource.Load()!=e{return}
	// Publish immutable data immediately, not after unrelated queued UI
	// work. The painter pins one pointer-derived sequence for its pass.
	// The UI queue is only a coalesced repaint notification.
	if b.T==0{
		e.vendorForming.Store(nil)
	}else{
		for{
			old:=e.vendorForming.Load()
			p:=nextVendorForming(old,b,at)
			if p==nil{return}
			if e.vendorForming.CompareAndSwap(old,p){break}
		}
	}
	if e.vendorFormingPaint.CompareAndSwap(false,true){
		a.post(func(){e.vendorFormingPaint.Store(false)})
	}
}
