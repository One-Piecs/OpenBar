package main

import(
	"context"
	"slices"
	"sync/atomic"
	"time"

	"candle/market"
)

// Identity is a generation token, not just the provider enum: Hub -> fallback
// -> Hub must still reject callbacks from the first Hub generation.
type marketSourceEpoch struct{
	source market.ChartSource
	endpoint *market.ChartEndpointScope // immutable for the applied chart generation
	vendorOHLCV bool // immutable for this source generation
	vendorSeedPending atomic.Bool
	vendorQuoteAt int64 // UI-thread, latest eligible Hub quote exchange time
	vendorLagSince int64 // UI-thread, first unresolved quote/tail discrepancy
	vendorTail market.Bar // last applied official snapshot row, not preview
	vendorForming atomic.Pointer[marketVendorForming] // immutable socket publication
	vendorFormingPaint atomic.Bool
	vendorPaint marketPaintLatency // UI thread, observed live frame -> painter commands
	vendorActivity atomic.Int64
	vendorHealthPending atomic.Bool
	vendorWasStale bool // UI-thread transition tracking
	lastVendorAt int64 // UI-thread application time, even for unchanged rows
	vendorTailChangedAt int64 // request cut of the last changed official tail
	vendorAlertClosedThrough int64
	marketRecoveryState
	resume marketResumeEpoch // optional proof, owned by this source generation
	candles marketCandleHealth
	vendorClosed marketVendorClosed
	// UI-thread receipt/application timestamps, not exchange event times.
	lastBarAt,lastPollAt int64
}

func(f *sharedFeed)beginMarketSource(source market.ChartSource,vendor ...bool)*marketSourceEpoch{
	return f.beginMarketSourceAt(source, nil, vendor...)
}

func(f *sharedFeed)beginMarketSourceAt(source market.ChartSource, endpoint *market.ChartEndpointScope, vendor ...bool)*marketSourceEpoch{
	if source != market.ChartHub { endpoint = nil }
	token:= &marketSourceEpoch{source:source,endpoint:endpoint,vendorOHLCV:source==market.ChartHub&&len(vendor)>0&&vendor[0]}
	token.vendorSeedPending.Store(token.vendorOHLCV&&len(vendor)>1&&vendor[1])
	f.marketSource.Store(token)
	return token
}

func(e *marketSourceEpoch) endpointCurrent() bool {
	return e == nil || e.endpoint.Current()
}

func(a *application)marketSourceDegraded()bool{
	if a.share==nil{return false}
	s:=a.share.marketSource.Load()
	return s!=nil && (s.source!=market.ChartHub || a.cell.marketSource!=s || !s.endpointCurrent())
}

// Source switches explicitly replace the chart's seed. They do not claim
// cross-provider price-basis equivalence or carry old signals across it.
func(a *application)replaceMarketSource(ctx context.Context,f *sharedFeed,sym,iv string,source market.ChartSource,rows []market.Bar,vendor ...bool){
	a.replaceMarketSourceAt(ctx,f,sym,iv,source,rows,nil,vendor...)
}

func(a *application)replaceMarketSourceAt(ctx context.Context,f *sharedFeed,sym,iv string,source market.ChartSource,rows []market.Bar,endpoint *market.ChartEndpointScope,vendor ...bool){
	if ctx.Err()!=nil{return}
	token:=f.beginMarketSourceAt(source,endpoint,vendor...)
	f.pricePreview.Store(nil)
	a.post(func(){
		if ctx.Err()!=nil || a.feeds[f.key]!=f || f.marketSource.Load()!=token{return}
		f.closedThrough=0
		if token.vendorOHLCV&&!token.vendorSeedPending.Load() {
			token.lastVendorAt=time.Now().UnixMilli()
			token.vendorTailChangedAt=token.lastVendorAt
			if len(rows)>0{token.vendorTail=rows[len(rows)-1]}
			if p,ok:=market.ParseInterval(iv);ok&&p.Intraday(){token.vendorAlertClosedThrough=marketVendorElapsedThrough(rows,token.lastVendorAt,p.Ms())}
		}
		a.each(f,func(){
			if a.cell==a.activeCell(){a.resetTradingChartContext()}
			a.resetWaveReplayState()
			a.replay,a.glide=replayState{},glide{}
			a.cell.marketSource=token
			a.bars,a.atStart=slices.Clone(rows),len(rows)<1000&&!token.vendorOHLCV
			a.loading,a.older,a.err,a.stream=false,false,"",connecting
			a.scale=prices{}
			a.view.offset=a.home()
			if (iv=="1h"||iv=="1d")&&a.waveData!=nil{a.invalidateWaveInputs(sym,iv)}
		})
		if a.waveData!=nil{a.waveData.invalidateSymbol(sym)}
		a.seedIndicatorAlerts(sym,iv,rows)
		if source==market.ChartHub{f.noteDemandRecovery(market.DemandSourceSwitch)}
	})
}
