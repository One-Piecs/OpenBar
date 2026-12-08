package main

import(
	"testing"
	"candle/market"
	"candle/market/v3feed"
)
func TestV3RawRefreshNoopRequiresExactObservations(t *testing.T){
	d:=v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"synthetic",Basis:"date-v1"}
	yes:=true
	alsoYes:=true
	o:=v3feed.Observation{Bar:v3feed.Bar{OpenAt:60000,Open:"100",High:"105",Low:"98",Close:"103",Volume:10,Confirmed:&yes},ReceivedAt:120001,Revision:"1",CommitID:"1"}
	before:=v3feed.Checkpoint{Dataset:d,Interval:v3feed.Interval{Start:1,End:120002},Cursor:"old",Bars:[]v3feed.Observation{o}}
	after:=before
	after.Interval=v3feed.Interval{Start:2,End:180002}
	after.Cursor="new"
	after.Bars=append([]v3feed.Observation(nil),before.Bars...)
	after.Bars[0].Bar.Confirmed=&alsoYes
	b:=[]market.Bar{{T:60000,O:100,H:105,L:98,C:103,V:10}}
	if !v3RawRefreshUnchanged(before,after,b,append([]market.Bar(nil),b...)){t.Fatal("no-op rollover invalidated")}
	after.Bars[0].Revision="2"
	if v3RawRefreshUnchanged(before,after,b,b){t.Fatal("revision hidden by float equality")}
	after.Bars[0]=o
	after.Bars[0].ReceivedAt++
	if v3RawRefreshUnchanged(before,after,b,b){t.Fatal("receipt change hidden")}
	after.Bars[0]=o
	next:=append(append([]market.Bar(nil),b...),market.Bar{T:120000})
	if v3RawRefreshUnchanged(before,after,b,next){t.Fatal("new aggregate bucket hidden")}
	after.Dataset.Scope="other"
	if v3RawRefreshUnchanged(before,after,b,b){t.Fatal("foreign dataset")}
}
