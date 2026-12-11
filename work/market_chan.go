package main

import (
	"fmt"
	"sort"
	"time"

	"candle/market"
)

// Only an applied source token establishes the Hub chart's data identity.
// Legacy unwrapped feeds retain their pre-existing store namespace.
func(a *application)chanMarketIdentity()(scope,source,basis string){
	if a.cell==nil||a.cell.marketSource==nil{return "","",""}
	epoch:=a.cell.marketSource
	if epoch.source==market.ChartHub{
		basis=marketAnalysisAdjustment(a,a.symbol,a.interval)
		return "hub-"+basis,"hub",basis
	}
	return fmt.Sprintf("fallback-%d",epoch.source),"fallback","unverified"
}

func(a *application)chanClosedInput()[]market.Bar{
	// Replay substeps must not count a partially assembled higher bar as
	// confirmed. Listed Hub bars use the existing session-aware close helper.
	if a.replay.active{return a.analysisClosedBars()}
	if epoch:=a.cell.marketSource;epoch!=nil{
		rows:=a.analysisClosedBars()
		if epoch.vendorOHLCV {
			// Use the original vendor close-reconciliation grace. Do not
			// promote a stale poll's forming candle by wall clock alone.
			now:=time.Now().UnixMilli()+a.clock
			if epoch.lastVendorAt==0{return nil}
			return chanVendorClosedPrefix(rows,a.symbol,analysisSessionTag(a,a.symbol),a.interval,min(now,epoch.lastVendorAt+a.clock))
		}
		return rows
	}
	rows,_:=splitAnalysisBars(a.bars,a.interval,time.Now().UnixMilli()+a.clock,false)
	return rows
}

func(a *application)chanPlanInputKey(bars []market.Bar,old bool,vwap ...bool)string{
	scope,_,_:=a.chanMarketIdentity()
	return fmt.Sprintf("%d/%d/%p/%s/%t/%t/%d/%x/%t/%t",a.gen,a.analysisReplayGen,a.cell.marketSource,scope,a.chanRTH(),old,len(bars),analysisBarsHash(bars),a.replay.active,len(vwap)>0&&vwap[0])
}

func(a *application)chanPlanRequestCurrent(key string,id int64)bool{
	for i:=range a.indicators{
		ind:=&a.indicators[i]
		if ind.ID==id&&ind.Kind==forkChanKind&&len(ind.Params)>0{
			return key==a.chanPlanInputKey(a.chanClosedInput(),ind.Params[0]!=0,chanShowBreakoutVWAP(ind.Params))
		}
	}
	return false
}

// A scoped persisted snapshot is usable only when its entire original
// input window is still verifiable. A short tail cannot prove that a deep
// historical correction left the prior structure unchanged.
func chanCheckpointMatches(bars []market.Bar,first,last int64,count int,hash uint64)bool{
	if count<=0||first<=0||last<first{return false}
	i:=sort.Search(len(bars),func(i int)bool{return bars[i].T>=first})
	j:=sort.Search(len(bars),func(i int)bool{return bars[i].T>=last})
	return i<len(bars)&&j<len(bars)&&bars[i].T==first&&bars[j].T==last&&j-i+1==count&&analysisBarsHash(bars[i:j+1])==hash
}


// CHAN only: match the existing VendorClosed 15-second close grace.
// This is a conservative time/receipt fence, not proof that a row is
// individually sealed. It never changes or delays the displayed candle.
func chanVendorClosedPrefix(rows []market.Bar,symbol,session,interval string,cut int64)[]market.Bar{
	iv,ok:=market.ParseInterval(interval)
	if !ok||!iv.Intraday(){return rows}
	for len(rows)>0{
		b:=rows[len(rows)-1]
		end,ok:=chanListedClose(symbol,session,interval,b.T)
		if ok&&end<=cut-15_000{break}
		rows=rows[:len(rows)-1]
	}
	return rows
}
