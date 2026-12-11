package main

import (
	"testing"

	"candle/market"
)

func TestMarketCandleEvidenceRequiresExactBucketAndSession(t *testing.T){
	var h marketCandleHealth
	p:=market.CandlePricePreview{T:60_000,At:61_000,Price:100,Session:"Pre"}
	h.observe(p,1000)
	if pending,notify:=h.retry(20_000);pending||notify{t.Fatal("quote without activity treated as missing trade")}
	p.HasTradeActivity=true
	h.observe(p,1000)
	h.observe(p,14_000)
	if pending,notify:=h.retry(15_999);!pending||notify{t.Fatal("grace or pending retry lost")}
	if pending,notify:=h.retry(16_000);!pending||!notify{t.Fatal("missing bucket not surfaced")}
	if _,notify:=h.retry(21_000);notify{t.Fatal("repeated UI notification")}
	h.cover([]market.Bar{{T:120_000,Session:"Pre"}})
	h.cover([]market.Bar{{T:60_000,Session:"Intraday"}})
	if !h.overdue(21_000){t.Fatal("later or different-session bar hid gap")}
	h.cover([]market.Bar{{T:60_000,Session:"Pre"},{T:120_000,Session:"Pre"}})
	if pending,notify:=h.retry(22_000);pending||notify||h.overdue(22_000){t.Fatal("exact row did not recover health")}
	p.T=120_000
	h.observe(p,23_000)
	if _,notify:=h.retry(38_000);!notify{t.Fatal("next missing bucket did not rearm")}
}

func TestMarketCandleEvidenceBoundedAndSourceScoped(t *testing.T){
	f:=&sharedFeed{}
	epoch:=f.beginMarketSource(market.ChartHub)
	for i:=1;i<=marketCandleEvidenceLimit+1;i++{
		epoch.candles.observe(market.CandlePricePreview{T:int64(i)*60_000,Session:"Overnight",HasTradeActivity:true},1000)
	}
	if epoch.candles.PendingCount()!=marketCandleEvidenceLimit||!epoch.candles.overdue(1000){t.Fatal("overflow did not fail closed")}
	next:=f.beginMarketSource(market.ChartHub)
	if next.candles.overdue(20_000){t.Fatal("old generation polluted new source")}
}

func TestMarketPollingOnlyReportsTailProgress(t *testing.T){
	before:=[]market.Bar{{T:60_000,C:100},{T:120_000,C:101}}
	for _,tc:=range []struct{rows []market.Bar;want bool}{
		{nil,false},
		{[]market.Bar{{T:60_000,C:99}},false},
		{[]market.Bar{{T:60_000,C:99},{T:120_000,C:101}},false},
		{[]market.Bar{{T:120_000,C:102}},true},
		{[]market.Bar{{T:180_000,C:102}},true},
	}{
		if got:=marketRecoveryUpdatesTail(before,tc.rows);got!=tc.want{t.Fatalf("tail update %v want %v",got,tc.want)}
	}
	a:=testApp()
	a.set.HubOff=false
	a.open("US:AAPL","1m")
	e:=a.share.beginMarketSource(market.ChartHub)
	a.cell.marketSource=e
	e.lastPollAt=20_000
	if !a.marketPollingCandles(20_000){t.Fatal("poll-only update not identified")}
	e.lastBarAt=19_000
	if a.marketPollingCandles(20_000){t.Fatal("recent push labelled polling")}
	if !a.marketPollingCandles(34_000){t.Fatal("poll recovery not displayed")}
	if a.marketPollingCandles(120_000){t.Fatal("old poll labelled current")}
	e.lastBarAt=21_000
	if a.marketPollingCandles(40_000){t.Fatal("new push did not supersede polling")}
	a.share.beginMarketSource(market.ChartFallback)
	if a.marketPollingCandles(40_000){t.Fatal("old provider polling leaked")}
}
