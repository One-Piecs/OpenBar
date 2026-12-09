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

// Same-bucket display only. A Hub aggregate may lag or contain incomplete
// trades. Do not accept a changed open or loss of an already observed extreme.
// A fresh vendor application fences all previously received previews.
func marketVendorFormingEligible(last market.Bar,p marketVendorForming,verifiedAt,period,now int64,eth bool)bool{
	b:=p.bar
	if period<=0||b.T!=last.T||now<last.T||now>=last.T+period||
		p.at<=verifiedAt||p.at<last.T||p.at>=last.T+period||p.at>now+2_000||p.at<now-10_000||
		b.Session==""||!strings.EqualFold(b.Session,last.Session)||(!eth&&!strings.EqualFold(b.Session,"intraday"))||
		!validVendorClosed(b)||b.O!=last.O||b.H<last.H||b.L>last.L{return false}
	return true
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
