package main

import (
	"testing"
	"candle/market"
)

func TestMarketShortGapRequiresExactClosedSnapshot(t *testing.T){
	var s marketCandleIntegrity
	s.note(market.CandleIntegrityNotice{Times:[]int64{60_000,120_000}})
	cut:=s.version()
	bar:=func(t int64)market.Bar{return market.Bar{T:t,O:100,H:102,L:99,C:101,V:20}}
	s.verify([]market.Bar{bar(60_000),bar(120_000)},cut,180_001,60_000)
	if !s.uncertain(){t.Fatal("forming/recent row cleared")}
	s.note(market.CandleIntegrityNotice{Times:[]int64{120_000}})
	s.verify([]market.Bar{bar(120_000)},cut,300_000,60_000)
	if !s.uncertain(){t.Fatal("old request cleared newer notice")}
	s.verify([]market.Bar{bar(180_000)},s.version(),300_000,60_000)
	if !s.uncertain(){t.Fatal("unrelated page cleared pending row")}
	s.verify([]market.Bar{bar(120_000)},s.version(),300_000,60_000)
	if s.uncertain(){t.Fatal("exact closed snapshot did not clear")}
	s.note(market.CandleIntegrityNotice{Unknown:true})
	s.verify([]market.Bar{bar(120_000)},s.version(),300_000,60_000)
	if !s.uncertain(){t.Fatal("unknown coverage cleared by recent page")}
}

func TestMarketSourceEpochNeverReusesGeneration(t *testing.T){
	f:=&sharedFeed{}
	a:=f.beginMarketSource(market.ChartHub)
	b:=f.beginMarketSource(market.ChartFallback)
	c:=f.beginMarketSource(market.ChartHub)
	if a==b || a==c || b==c || f.marketSource.Load()!=c{t.Fatal("source generation reused")}
}

func TestMarketIntegrityRepeatNoticeCoalescesUIButKeepsCut(t *testing.T){
	var s marketCandleIntegrity
	n:=market.CandleIntegrityNotice{Times:[]int64{60_000}}
	if !s.note(n){t.Fatal("first integrity transition missing")}
	cut:=s.version()
	if s.note(n)||s.version()<=cut{t.Fatal("repeat notice lost watermark or repeated transition")}
	s.verify([]market.Bar{{T:60_000,O:100,H:102,L:99,C:101,V:20}},cut,300_000,60_000)
	if !s.uncertain(){t.Fatal("old response cleared repeated notice")}
}
