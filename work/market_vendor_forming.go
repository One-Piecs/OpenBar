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
 // A changed vendor tail fences earlier same-bucket observations.
func marketVendorFormingEligible(last market.Bar,p marketVendorForming,verifiedAt,period,now int64,eth bool)bool{
	b:=p.bar
	if period<=0||b.T<last.T||b.T>last.T+period||now<b.T||now>=b.T+period||
		p.at<b.T||p.at>=b.T+period||p.at>now+2_000||p.at<now-10_000||
		!validVendorClosed(b){return false}
	switch strings.ToLower(b.Session){
	case "intraday":
	case "pre","post","overnight":if !eth{return false}
	default:return false
	}
	if b.T>last.T{return b.T==last.T+period}
	return p.at>verifiedAt&&strings.EqualFold(b.Session,last.Session)&&b.O==last.O&&b.H>=last.H&&b.L<=last.L
}

// Keep only one provisional row per provider generation, and coalesce
// redraw requests independently from the authoritative recovery worker.
func(a *application)publishVendorForming(ctx context.Context,f *sharedFeed,e *marketSourceEpoch,b market.Bar,at int64){
	if ctx.Err()!=nil||f.marketSource.Load()!=e{return}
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
