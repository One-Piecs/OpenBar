package main

import (
	"slices"
	"sort"

	"candle/market"
)

// A bounded snapshot is already fully validated and projected. Reveal its
// earlier rows locally; never fetch a new range or splice another factor pin.
const v3ChartPageSize = 1000

func v3ChartWindowStart(bars []market.Bar,first int64)int{
	start:=max(0,len(bars)-v3ChartPageSize)
	if first>0{
		start=min(start,sort.Search(len(bars),func(i int)bool{return bars[i].T>=first}))
	}
	return start
}

func (a *application) loadOlderV3Page(){
	f:=a.share
	if f==nil||a.feeds[f.key]!=f||len(a.bars)==0||a.replay.active||a.loading||a.err!=""{return}
	all:=f.v3Bars
	at:=sort.Search(len(all),func(i int)bool{return all[i].T>=a.bars[0].T})
	// The visible suffix must belong to this exact UI-owned projection.
	if at>=len(all)||!slices.Equal(a.bars,all[at:]){return}
	start:=max(0,at-v3ChartPageSize)
	if at>start{
		a.olderCame(slices.Clone(all[start:at]),nil)
	}
	a.atStart=start==0
}
