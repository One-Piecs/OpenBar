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
		p.at<b.T||p.at>=b.T+period||p.at>now+2_000||p.at<now-10_000||
		!validVendorClosed(b){return false}
	switch strings.ToLower(b.Session){
	case "intraday":
	case "pre","post","overnight":if !eth{return false}
	default:return false
	}
	if b.T>last.T{return b.T==last.T+period}
	if !strings.EqualFold(b.Session,last.Session)||b.O!=last.O||b.H<last.H||b.L>last.L||b.V<last.V{return false}
	// A later vendor response may still contain an earlier cumulative
	// state. More volume with compatible OHLC wins for display only.
	// Equal-volume price-only updates need the receipt fence.
	return b.V>last.V||p.at>verifiedAt
}

// Keep only one provisional row per provider generation, and coalesce
// redraw requests independently from the authoritative recovery worker.
func(a *application)publishVendorForming(ctx context.Context,f *sharedFeed,e *marketSourceEpoch,b market.Bar,at int64){
	if ctx.Err()!=nil||f.marketSource.Load()!=e{return}
	// The socket writes only to an inbox. Every chart consumer reads the
	// same UI-applied pointer, so a frame cannot mix two socket updates.
	p:=&marketVendorForming{bar:b,at:at}
	for{
		pending:=e.vendorFormingInbox.Load()
		old:=pending
		if old==nil{old=e.vendorForming.Load()}
		if b.T!=0&&old!=nil&&old.bar.T!=0&&(b.T<old.bar.T||at<old.at){return}
		if e.vendorFormingInbox.CompareAndSwap(pending,p){break}
	}
	if e.vendorFormingPaint.CompareAndSwap(false,true){
		a.post(func(){
			e.vendorFormingPaint.Store(false)
			p:=e.vendorFormingInbox.Swap(nil)
			if p==nil||ctx.Err()!=nil||f.marketSource.Load()!=e{return}
			if p.bar.T==0{e.vendorForming.Store(nil)}else{e.vendorForming.Store(p)}
		})
	}
}
