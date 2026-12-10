package main

import (
	"time"

	"candle/market"
)

const (
	marketCandleGraceMs = market.CandleGraceMs
	marketCandleEvidenceLimit = market.CandleEvidenceLimit
	marketPollStatusMs = 90_000
)

type marketCandleHealth struct{ market.CandleHealth }
func (h *marketCandleHealth) observe(p market.CandlePricePreview, now int64) { h.Observe(p, now) }
func (h *marketCandleHealth) cover(rows []market.Bar) { h.Cover(rows) }
func (h *marketCandleHealth) overdue(now int64) bool { return h.Overdue(now) }
func (h *marketCandleHealth) retry(now int64) (bool, bool) { return h.Retry(now) }

func(a *application)marketCandleMissing()bool{
	if a.share==nil{return false}
	epoch:=a.share.marketSource.Load()
	return epoch!=nil&&epoch.source==market.ChartHub&&a.cell.marketSource==epoch&&epoch.candles.overdue(time.Now().UnixMilli())
}

func(a *application)marketPollingCandles(now int64)bool{
	if a.share==nil{return false}
	epoch:=a.share.marketSource.Load()
	return epoch!=nil&&epoch.source==market.ChartHub&&a.cell.marketSource==epoch&&epoch.lastPollAt>0&&
		epoch.lastPollAt>=epoch.lastBarAt&&now>=epoch.lastPollAt&&now-epoch.lastPollAt<=marketPollStatusMs&&
		(epoch.lastBarAt==0||now-epoch.lastBarAt>=marketCandleGraceMs)
}

func marketRecoveryUpdatesTail(before,rows []market.Bar)bool{
	if len(rows)==0{return false}
	if len(before)==0{return true}
	last:=before[len(before)-1]
	tail:=rows[len(rows)-1]
	return tail.T>last.T||tail.T==last.T&&tail!=last
}

func(a *application)marketVendorStatus(now int64)(active,stale bool){
	if a.share==nil{return false,false}
	e:=a.share.marketSource.Load()
	if e==nil||e!=a.cell.marketSource||!e.vendorOHLCV{return false,false}
	return true,e.vendorStale(now)
}

func(e *marketSourceEpoch)vendorStale(now int64)bool{
	if !e.vendorOHLCV{return false}
	if e.vendorSeedPending.Load()||e.vendorLagging(now){return true}
	maxAge:=int64(90_000)
	if marketVendorRecentlyActive(e.vendorActivity.Load(),now){maxAge=35_000}
	return e.lastVendorAt==0||now<e.lastVendorAt||now-e.lastVendorAt>maxAge
}

// A successful upstream request can still return an older tail. A quote
// is evidence of divergence, not authority to fabricate a missing candle.
func(e *marketSourceEpoch)vendorObserveQuote(at,now,period int64){
	if at<=0||period<=0||at<now-120_000||at>now+2_000{return}
	if at>e.vendorQuoteAt{e.vendorQuoteAt=at}
	e.vendorCheckLag(now,period)
}
func(e *marketSourceEpoch)vendorCheckLag(now,period int64){
	if period<=0||e.vendorTail.T<=0{return}
	if e.vendorQuoteAt>=e.vendorTail.T+period{
		if e.vendorLagSince==0{e.vendorLagSince=now}
	}else{e.vendorLagSince=0}
}
func(e *marketSourceEpoch)vendorLagging(now int64)bool{
	return e.vendorLagSince>0&&now>=e.vendorLagSince&&now-e.vendorLagSince>=marketCandleGraceMs
}
