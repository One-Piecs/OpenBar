package main

import(
	"context"
	"slices"

	"candle/market"
)

// Identity is a generation token, not just the provider enum: Hub -> fallback
// -> Hub must still reject callbacks from the first Hub generation.
type marketSourceEpoch struct{
	source market.ChartSource
	candles marketCandleHealth
	vendorClosed marketVendorClosed
	// UI-thread receipt/application timestamps, not exchange event times.
	lastBarAt,lastPollAt int64
}

func(f *sharedFeed)beginMarketSource(source market.ChartSource)*marketSourceEpoch{
	token:= &marketSourceEpoch{source:source}
	f.marketSource.Store(token)
	return token
}

func(a *application)marketSourceDegraded()bool{
	if a.share==nil{return false}
	s:=a.share.marketSource.Load()
	return s!=nil && (s.source!=market.ChartHub || a.cell.marketSource!=s)
}

// Source switches explicitly replace the chart's seed. They do not claim
// cross-provider price-basis equivalence or carry old signals across it.
func(a *application)replaceMarketSource(ctx context.Context,f *sharedFeed,sym,iv string,source market.ChartSource,rows []market.Bar){
	if ctx.Err()!=nil{return}
	token:=f.beginMarketSource(source)
	f.recoveryAnchor.Store(0)
	f.pricePreview.Store(nil)
	a.post(func(){
		if ctx.Err()!=nil || a.feeds[f.key]!=f || f.marketSource.Load()!=token{return}
		f.closedThrough=0
		a.each(f,func(){
			if a.cell==a.activeCell(){a.resetTradingChartContext()}
			a.resetWaveReplayState()
			a.replay,a.glide=replayState{},glide{}
			a.cell.marketSource=token
			a.bars,a.atStart=slices.Clone(rows),len(rows)<1000
			a.loading,a.older,a.err,a.stream=false,false,"",connecting
			a.scale=prices{}
			a.view.offset=a.home()
			if (iv=="1h"||iv=="1d")&&a.waveData!=nil{a.invalidateWaveInputs(sym,iv)}
		})
		if a.waveData!=nil{a.waveData.invalidateSymbol(sym)}
		a.seedIndicatorAlerts(sym,iv,rows)
		if source==market.ChartHub{select{case f.recoverMarket<-struct{}{}:default:}}
	})
}
