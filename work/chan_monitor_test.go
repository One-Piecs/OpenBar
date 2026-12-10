package main

import(
	"fmt"
	"testing"
	"candle/market"
)

func TestChanMonitorSelection(t *testing.T){
	syms:=[]string{"","BTCUSDT","BTCUSDT","US:AAPL"}
	for i:=0;i<20;i++{syms=append(syms,fmt.Sprintf("TEST%dUSDT",i))}
	got:=chanWatchSymbols(syms)
	if len(got)!=12||got[0]!="BTCUSDT"||got[1]!="US:AAPL"{t.Fatalf("%v",got)}
}

func TestChanMonitorNoHistoricalNotification(t *testing.T){
	s,bars:=snapshotFixture(t,"long","close-above")
	row:=chanWatchRow{Symbol:s.Symbol,Status:"ready"}
	// First scan establishes a new baseline, even if an old plan was saved.
	first:=chanMonitorAdvance(row,chanWatchRow{},bars,s.Forecast,1000)
	if len(first.Events)!=0||!first.Plans[0].valid(){t.Fatalf("%+v",first)}
	bars=append(bars,market.Bar{T:2000,O:100,H:103,L:99,C:102,V:1})
	next:=chanMonitorAdvance(row,first,bars,s.Forecast,2000)
	if len(next.Events)!=1||next.Events[0].Kind!="condition-met"{t.Fatalf("%+v",next)}
	again:=chanMonitorAdvance(row,next,bars,s.Forecast,3000)
	if len(again.Events)!=0{t.Fatal("repeated event")}
	first.Status="error"
	recovered:=chanMonitorAdvance(row,first,bars,s.Forecast,3000)
	if len(recovered.Events)!=0{t.Fatal("recovery backfilled an event")}
}
