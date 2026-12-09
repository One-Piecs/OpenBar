package main

import (
	"fmt"
	"time"

	"candle/market"
)

// Only an applied source token establishes the Hub chart's data identity.
// Legacy unwrapped feeds retain their pre-existing store namespace.
func(a *application)chanMarketIdentity()(scope,source,basis string){
	if a.cell==nil||a.cell.marketSource==nil{return "","",""}
	epoch:=a.cell.marketSource
	if epoch.source==market.ChartHub{
		basis=waveAdjustmentFor(a,a.symbol,a.interval)
		return "hub-"+basis,"hub",basis
	}
	return fmt.Sprintf("fallback-%d",epoch.source),"fallback","unverified"
}

func(a *application)chanClosedInput()[]market.Bar{
	// Replay substeps must not count a partially assembled higher bar as
	// confirmed. Listed Hub bars use the existing session-aware close helper.
	if a.replay.active||a.cell.marketSource!=nil{return a.splitWaveClosedBars()}
	rows,_:=splitChanBars(a.bars,a.interval,time.Now().UnixMilli()+a.clock,false)
	return rows
}

func(a *application)chanPlanInputKey(bars []market.Bar,old bool)string{
	scope,_,_:=a.chanMarketIdentity()
	return fmt.Sprintf("%d/%d/%p/%s/%t/%t/%d/%x/%t",a.gen,a.waveReplayGen,a.cell.marketSource,scope,a.chanRTH(),old,len(bars),chanBarsHash(bars),a.replay.active)
}

func(a *application)chanPlanRequestCurrent(key string,id int64)bool{
	for i:=range a.indicators{
		ind:=&a.indicators[i]
		if ind.ID==id&&ind.Kind=="chan"&&len(ind.Params)>0{
			return key==a.chanPlanInputKey(a.chanClosedInput(),ind.Params[0]!=0)
		}
	}
	return false
}
