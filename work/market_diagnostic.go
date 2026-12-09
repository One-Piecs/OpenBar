package main

import (
	"fmt"
	"time"
	"strings"

	"candle/market"
)

func(a *application)marketDataDiagnostic()string{
	if a.share==nil{return ""}
	e:=a.share.marketSource.Load()
	if e==nil{return ""}
	if a.cell.marketSource!=e{return "Source transition pending"}
	session:="RTH"
	if a.eth(){session="ETH"}
	parts:=[]string{a.symbol+" "+a.interval+" "+session}
	switch e.source{
	case market.ChartHub:parts=append(parts,"Longbridge Hub")
	case market.ChartFallback:parts=append(parts,"Fallback feed")
	case market.ChartSecondary:parts=append(parts,"Secondary fallback feed")
	}
	if e.vendorOHLCV{
		if e.vendorSeedPending.Load(){parts=append(parts,"Unverified bootstrap")}
		if b:=e.vendorTail;b.T>0{
			parts=append(parts,fmt.Sprintf("Vendor %s %s O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",time.UnixMilli(b.T).UTC().Format("2006-01-02 15:04:05 UTC"),b.Session,b.O,b.H,b.L,b.C,b.V))
		}
		if e.lastVendorAt>0{parts=append(parts,"Received "+time.UnixMilli(e.lastVendorAt).UTC().Format("15:04:05 UTC"))}
		if e.vendorQuoteAt>0{parts=append(parts,"Quote "+time.UnixMilli(e.vendorQuoteAt).UTC().Format("15:04:05 UTC"))}
		if e.vendorLagging(time.Now().UnixMilli()){parts=append(parts,"Quote ahead of vendor candle; not verified current")}
	}
	if bars:=a.live();len(bars)>0{
		b:=bars[len(bars)-1]
		parts=append(parts,fmt.Sprintf("Chart %s %s O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",time.UnixMilli(b.T).UTC().Format("2006-01-02 15:04:05 UTC"),b.Session,b.O,b.H,b.L,b.C,b.V))
	}
	if reason:=a.share.marketDiagnostic.Load();reason!=nil&&*reason!=""{parts=append(parts,*reason)}
	return strings.Join(parts,"\n")
}
