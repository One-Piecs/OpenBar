package main

import (
	"testing"
	"candle/chanlun"
)

func TestChanHistoryConfirmation(t *testing.T){
	p:=chanPoint{Index:6,Price:120}
	ch:=chanChart{SegmentZones:[]chanZone{{Low:90,High:110,Candidate:&p}},Segments:[]chanLeg{{To:p,Confirmed:true,Known:9}}}
	ds:=[]chanlun.DivergenceSignal{{Point:chanPoint{Index:3,Price:115},Top:true,Known:5}}
	got:=chanHistorySignals(ch,ds,9)
	if len(got)!=1||got[0].Known!=5{t.Fatalf("premature retest %+v",got)}
	got=chanHistorySignals(ch,ds,10)
	if len(got)!=2||got[0].Known!=9||got[0].Label!="类三买候选"||got[1].Known!=5{t.Fatalf("bad history %+v",got)}
}

func TestChanHistoryVisibleLimit(t *testing.T){
	if chanHistoryVisibleLimit(0)!=3||chanHistoryVisibleLimit(13)!=13{t.Fatal("unexpected history view limit")}
}
