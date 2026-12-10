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


func TestChanLinkedSnapshotCannotAgeIntoClosedBar(t *testing.T) {
	ctx:=chanForecastContext{Market:"crypto",Symbol:"BTCUSDT",Interval:"1h"}
	base:=int64(1800000000000)
	bars:=[]market.Bar{{T:base,O:100,H:103,L:99,C:102,V:1},{T:base+3600000,O:102,H:110,L:101,C:109,V:1}}
	s:=chanLinkedState{LoadedAt:base+5400000}
	got,ok:=s.observation(0,bars,ctx,"default","1h",base+7200000,false,false)
	if !ok||got.Bar!=bars[0] {t.Fatalf("stale forming bar promoted: %+v",got)}
	got,ok=s.observation(0,bars,ctx,"default","1h",base+7200000,false,true)
	if !ok||got.Bar!=bars[1] {t.Fatalf("primary closed bar hidden: %+v",got)}
	bars[1].C=108
	got,ok=s.observation(0,bars,ctx,"default","1h",base+7200000,false,true)
	if !ok||got.Bar.C!=108 {t.Fatalf("primary correction ignored: %+v",got)}
}
