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


func TestMarketRecoveryStateIsolatedBySourceGeneration(t *testing.T){
	f:=&sharedFeed{recoverMarket:make(chan struct{},1)}
	old:=f.beginMarketSource(market.ChartHub)
	old.integrity.note(market.CandleIntegrityNotice{Unknown:true})
	f.requireMarketAnchor(60_000)
	cut:=old.integrity.version()
	if old.recoveryAnchor.Load()!=60_000||!old.integrity.uncertain(){t.Fatal("old generation lost its protection")}
	next:=f.beginMarketSource(market.ChartHub,true,true)
	if next.integrity.uncertain()||next.recoveryAnchor.Load()!=0||!next.vendorSeedPending.Load(){t.Fatal("replacement inherited previous state or lost pending seed gate")}
	next.integrity.note(market.CandleIntegrityNotice{Times:[]int64{120_000}})
	f.requireMarketAnchor(120_000)
	old.integrity.verify([]market.Bar{{T:120_000,O:100,H:102,L:99,C:101,V:20}},cut,300_000,60_000)
	old.recoveryAnchor.Store(0)
	if !old.integrity.uncertain()||!next.integrity.uncertain()||next.recoveryAnchor.Load()!=120_000{t.Fatal("old response affected replacement recovery")}
	if f.recoveryAt(next)!=&next.marketRecoveryState||f.recoveryAt(nil)!=&f.marketRecoveryState{t.Fatal("recovery owner mismatch")}
}


func TestMarketRecoveryWatermarkBelongsToRetainedSeries(t *testing.T){
	f:=&sharedFeed{}
	old:=f.beginMarketSource(market.ChartHub)
	old.watermark.mark(60_000)
	cut:=old.watermark.version()
	next:=f.beginMarketSource(market.ChartHub)
	if next.watermark.version()!=0{t.Fatal("new generation inherited old watermark")}
	nextCut:=next.watermark.version()
	old.watermark.mark(120_000)
	row:=market.Bar{T:120_000,O:100,H:102,L:99,C:101,V:20}
	if len(old.watermark.safe([]market.Bar{row},cut))!=0{t.Fatal("old push fence lost")}
	if got:=next.watermark.safe([]market.Bar{row},nextCut);len(got)!=1||got[0]!=row{t.Fatal("retired push suppressed new endpoint history")}
	next.watermark.mark(row.T)
	if len(next.watermark.safe([]market.Bar{row},nextCut))!=0{t.Fatal("new push lost protection")}
}
