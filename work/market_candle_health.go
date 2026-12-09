package main

import (
	"sort"
	"strings"
	"sync"
	"time"

	"candle/market"
)

const (
	marketCandleGraceMs = 15_000
	marketCandleEvidenceLimit = 128
	marketPollStatusMs = 90_000
)

type marketCandleEvidence struct {
	session string
	since int64
}

// Evidence belongs to one provider generation, not to a chart's view.
// Never manufacture OHLCV or infer continuity from a later bucket.
type marketCandleHealth struct{
	mu sync.Mutex
	pending map[int64]marketCandleEvidence
	overflow bool
	notified bool
}

func(h *marketCandleHealth)observe(p market.CandlePricePreview,now int64){
	if !p.HasTradeActivity||p.T<=0||p.Session==""||now<=0{return}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _,exists:=h.pending[p.T];exists{return}
	if len(h.pending)>=marketCandleEvidenceLimit{h.overflow=true;return}
	if h.pending==nil{h.pending=make(map[int64]marketCandleEvidence)}
	h.pending[p.T]=marketCandleEvidence{session:p.Session,since:now}
}

func(h *marketCandleHealth)cover(rows []market.Bar){
	h.mu.Lock()
	defer h.mu.Unlock()
	for t,p:=range h.pending{
		i:=sort.Search(len(rows),func(i int)bool{return rows[i].T>=t})
		if i<len(rows)&&rows[i].T==t&&strings.EqualFold(rows[i].Session,p.session){
			delete(h.pending,t)
		}
	}
	if len(h.pending)==0&&!h.overflow{h.notified=false}
}

func(h *marketCandleHealth)overdueLocked(now int64)bool{
	if h.overflow{return true}
	for _,p:=range h.pending{if now-p.since>=marketCandleGraceMs{return true}}
	return false
}
func(h *marketCandleHealth)overdue(now int64)bool{
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.overdueLocked(now)
}

// Notify once per transition, not once per tick while the UI is hidden.
func(h *marketCandleHealth)retry(now int64)(pending,notify bool){
	h.mu.Lock()
	defer h.mu.Unlock()
	late:=h.overdueLocked(now)
	notify=late&&!h.notified
	h.notified=late
	return len(h.pending)>0,notify
}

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
