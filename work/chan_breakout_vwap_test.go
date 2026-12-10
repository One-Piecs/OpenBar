package main

import (
	"math"
	"testing"
	"candle/market"
)

func TestChanBreakoutVWAPReferenceWeights(t *testing.T){
	b:=[]market.Bar{{T:1,O:999,H:1001,L:997,C:999,V:1000},{T:2,O:110,H:118,L:102,C:104,V:2},{T:3,O:114,H:116,L:112,C:114,V:4},{T:4,O:114,H:114,L:114,C:114}}
	r:=chanWeightedBreakout(b,1,true)
	if r.Status!="ready"||len(r.Points)!=3||r.Points[0].VWAP!=108||r.Points[1].VWAP!=112||r.Points[2].VWAP!=112{t.Fatalf("%+v",r)}
	b=append(b,market.Bar{T:5,O:116,H:118,L:114,C:116})
	if got:=chanWeightedBreakout(b,1,true);got.Status!="no-volume"||len(got.Points)!=0{t.Fatalf("missing volume accepted %+v",got)}
}

func TestChanBreakoutVWAPReferencePrefix(t *testing.T){
	var bars []market.Bar
	for i:=0;i<80;i++{
		p:=100+7*math.Sin(float64(i)/3)+3*math.Sin(float64(i)/11)
		bars=append(bars,market.Bar{T:1767225600000+int64(i)*3600000,O:p,H:p+1,L:p-1,C:p,V:2})
	}
	cut:=len(bars)
	for i:=0;i<20;i++{bars=append(bars,market.Bar{T:bars[len(bars)-1].T+3600000,O:111,H:113,L:109,C:111,V:2})}
	calc:=func(b []market.Bar,n int,prev chanBreakoutVWAP)chanBreakoutVWAP{return computeChanBreakoutVWAP(b,"BTCUSDT","default","","1h",false,n,prev)}
	before:=calc(bars[:cut],0,chanBreakoutVWAP{})
	full:=calc(bars,0,chanBreakoutVWAP{})
	increment:=calc(bars,cut,before)
	if full.Status!="ready"||full.Anchor!=80||!full.Up||len(full.Points)!=20{t.Fatalf("reference breakout %+v",full)}
	if increment.Status!=full.Status||increment.Anchor!=full.Anchor||len(increment.Points)!=len(full.Points){t.Fatalf("incremental result %+v",increment)}
	for i,p:=range increment.Points{if p!=full.Points[i]{t.Fatal("incremental VWAP differs")}}
	bars[80].T+=3600000
	if got:=calc(bars,0,chanBreakoutVWAP{});got.Status!="incomplete"{t.Fatalf("gap accepted %+v",got)}
}

func TestChanBreakoutVWAPListedAdjacency(t *testing.T){
	for _,tc:=range []struct{symbol,session,iv,a,b string;want bool}{
		{"SSE:600519","default","1h","2026-09-14T10:30:00+08:00","2026-09-14T13:00:00+08:00",true},
		{"SSE:600519","default","1h","2026-09-14T10:30:00+08:00","2026-09-14T14:00:00+08:00",false},
		{"US:AAPL","rth","4h","2025-11-26T13:30:00-05:00","2025-11-28T09:30:00-05:00",true},
		{"US:AAPL","rth","4h","2025-11-26T09:30:00-05:00","2025-11-28T09:30:00-05:00",false},
		{"US:AAPL","eth","1h","2026-12-07T19:00:00-05:00","2026-12-07T21:00:00-05:00",true},
	}{
		a,b:=market.Bar{T:chanTimeFixture(t,tc.a)},market.Bar{T:chanTimeFixture(t,tc.b)}
		if got:=chanBreakoutAdjacent(tc.symbol,tc.session,"hub",tc.iv,a,b);got!=tc.want{t.Fatalf("%+v got %t",tc,got)}
		if chanBreakoutAdjacent(tc.symbol,tc.session,"fallback",tc.iv,a,b){t.Fatal("fallback continuity treated as verified")}
	}
}
