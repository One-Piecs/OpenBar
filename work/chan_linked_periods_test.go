package main

import (
	"testing"
	"candle/market"
)

func TestChanLinkedAtClosedPrefix(t *testing.T){
	ctx:=chanForecastContext{Market:"crypto",Symbol:"BTCUSDT",Interval:"1h"}
	base:=int64(1800000000000)
	bars:=[]market.Bar{{T:base,O:100,H:103,L:99,C:102,V:1},{T:base+3600000,O:102,H:110,L:101,C:109,V:1}}
	if _,ok:=chanLinkedAt(bars,ctx,"default","1h",base+3599999,false);ok{t.Fatal("forming candle leaked")}
	full,ok:=chanLinkedAt(bars,ctx,"default","1h",base+3600000,false)
	prefix,ok2:=chanLinkedAt(bars[:1],ctx,"default","1h",base+3600000,false)
	if !ok||!ok2||full!=prefix||full.Bar.C!=102||full.AsOf!=base+3600000{t.Fatalf("prefix mismatch %+v %+v",full,prefix)}
}
