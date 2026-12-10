package main

import (
	"path/filepath"
	"testing"
	"time"
	"candle/market"
)

func TestChanHubMetadataRepairDoesNotEndFrozenForecast(t *testing.T){
	s,bars:=snapshotFixture(t,"long","close-above")
	s.Scope="hub-none"
	original:=s
	for i:=0;i<10;i++{
		bars[0].V+=100
		bars[0].Session="Regular"
		if s.resume(bars)||s.terminal()||s.Created!=original.Created||s.InputHash!=original.InputHash||len(s.Events)!=0{
			t.Fatal("metadata repair changed frozen lifecycle")
		}
	}
	bars=append(bars,market.Bar{T:2000,O:100,H:103,L:99,C:102,V:1})
	if !s.resume(bars)||s.Status!="triggered"||len(s.Events)!=1||s.Events[0].Kind!="condition-met"||s.Audit.Hash!=original.Audit.Hash{
		t.Fatalf("real next close did not trigger: %+v",s)
	}
	bars[0].H+=1
	if !s.resume(bars)||s.Reason!="history-changed"{t.Fatal("real deep price repair was ignored")}
}

func TestChanVendorForecastCloseGrace(t *testing.T){
	ny,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	start:=time.Date(2026,12,10,11,17,0,0,ny).UnixMilli()
	rows:=[]market.Bar{{T:start,O:3.92,H:3.93,L:3.91,C:3.92,V:500},{T:start+60_000,O:3.92,H:3.92,L:3.92,C:3.92,V:500}}
	closeAt:=start+120_000
	for _,tc:=range []struct{cut int64;want int}{{closeAt-1,1},{closeAt,1},{closeAt+14_999,1},{closeAt+15_000,2}}{
		if got:=chanVendorClosedPrefix(rows,"US:AXTX","eth","1m",tc.cut);len(got)!=tc.want{t.Fatalf("cut %d: got %d want %d",tc.cut,len(got),tc.want)}
	}
}

func TestChanUncertainFeedRetainsFrozenRecord(t *testing.T){
	a:=testApp()
	a.symbol,a.interval="BTCUSDT","1m"
	a.file=filepath.Join(t.TempDir(),"settings.json")
	snap,bars:=snapshotFixture(t,"long","close-above")
	key:=chanForecastSnapshotKey(a.symbol,a.interval,false,a.rth(),"long")
	a.forecastStore.load(a.chanForecastSnapshotPath())
	if err:=a.forecastStore.put(key,snap);err!=nil{t.Fatal(err)}
	s:=&series{chanSeriesState:&chanSeriesState{forecastDraft:snap.Forecast}}
	a.err="offline"
	bars=append(bars,market.Bar{T:2000,O:100,H:103,L:99,C:102,V:1})
	a.syncChanForecastSnapshot(s,bars,false)
	if s.forecastSnapshotKey!=key||s.forecastSnapshot.Status!="waiting"||len(s.forecastSnapshot.Events)!=0{t.Fatal("paused feed changed frozen state")}
	a.err=""
	a.syncChanForecastSnapshot(s,bars,false)
	if s.forecastSnapshot.Status!="triggered"||len(s.forecastSnapshot.Events)!=1{t.Fatal("recovery did not resume original record")}
}
