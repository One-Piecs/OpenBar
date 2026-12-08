package main

import (
	"errors"
	"testing"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

func TestV3HistoryPagesUseSameProjection(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.open("US:AAPL","1m")
	f:=a.share
	v:=f.feed.(v3ChartFeed)
	bars:=fakeBars(2501,60_000)
	a.publishV3Chart(f.ctx,f,v,bars,nil)
	if len(a.bars)!=1000||a.atStart{t.Fatal("initial window")}
	a.loadOlderV3Page()
	if len(a.bars)!=2000||a.atStart{t.Fatal("first page")}
	a.loadOlderV3Page()
	if len(a.bars)!=2501||!a.atStart{t.Fatal("final page")}
	corrected:=append([]market.Bar(nil),bars...)
	corrected[0].H+=100
	a.publishV3Chart(f.ctx,f,v,corrected,nil)
	if len(a.bars)!=2501||a.bars[0].H!=corrected[0].H||bars[0].H==corrected[0].H{t.Fatal("revision lost visible history or mutated previous projection")}
}

func TestV3ChartDisplayPriceDoesNotMixRawAndAdjusted(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.open("US:AAPL","1m")
	f:=a.share
	a.publishV3Chart(f.ctx,f,f.feed.(v3ChartFeed),[]market.Bar{{T:60000,C:50}},nil)
	a.quotes[a.symbol]=market.Ticker{Last:999,Open:999}
	last,from,_,ok,moved:=a.chartDisplayPrice()
	if last!=50||from!=0||!ok||moved{t.Fatal(last,from,ok,moved)}
	now:=time.Now().UnixMilli()
	a.v3DisplayQuotes=map[string]v3feed.Quote{a.symbol:{Last:"100",PrevClose:"95",EventAt:now-1000,ReceivedAt:now-500,Session:"unknown"}}
	last,from,_,ok,moved=a.chartDisplayPrice()
	if last!=100||from!=0||!ok||moved||a.bars[0].C!=50||a.quotes[a.symbol].Last!=999{t.Fatal(last,from,ok,moved)}
}

func TestV3FailureQuarantinesLastProjection(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.open("US:AAPL","1m")
	f:=a.share
	v:=f.feed.(v3ChartFeed)
	bars:=fakeBars(120,60000)
	a.publishV3Chart(f.ctx,f,v,bars,nil)
	a.publishV3Chart(f.ctx,f,v,nil,errors.New("revision rejected"))
	if len(a.bars)!=0||len(a.live())!=0||len(f.v3Bars)!=0||len(a.v3StaleBars)!=120||a.err==""||a.feeds[f.key]==f{t.Fatal("stale projection leaked or disappeared")}
	a.loadOlderV3Page()
	if len(a.bars)!=0{t.Fatal("stale data re-admitted")}
	a.open("US:MSFT","1m")
	if len(a.v3StaleBars)!=0{t.Fatal("foreign stale chart retained")}
}
func TestV3FactorRollCadence(t *testing.T){
	for i:=1;i<=120;i++{
		if !v3ShouldRollFactor("1m",i)||v3ShouldRollFactor("1d",i)!=(i%10==0){t.Fatal(i)}
	}
}
