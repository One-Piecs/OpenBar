package main

import(
	"errors"
	"slices"
	"testing"
	"time"
	"candle/market"
	"candle/market/v3feed"
)
func TestV3ProvisionalDisplayTicketIsolatedFromHistory(t *testing.T){
	t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","none")
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.set.Chart.Type=""
	a.open("US:AAPL","1m")
	f:=a.share;v:=f.feed.(v3ChartFeed)
	start:=int64(1800000000000)
	now:=time.UnixMilli(start+1000)
	bars:=[]market.Bar{{T:start-60000,O:100,H:105,L:98,C:103,V:10}}
	a.publishV3Chart(f.ctx,f,v,bars,nil)
	g:=a.gen
	ticket:=v3feed.DisplayTicket{Reference:v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"fixture",Basis:"date-v1"},ExpiresAt:start+15000,Candle:v3feed.ProvisionalCandle{OpenAt:start,Open:"103",High:"105",Low:"101",Close:"104",Volume:"9",ReceivedAt:start+999,KnownAt:start+1000,LocalRevision:"1"}}
	a.publishProvisionalTicket(f.ctx,f,ticket)
	if c,ok:=a.provisionalForDraw(a.bars,now);!ok||c.Close!="104"{t.Fatal(c,ok)}
	if a.gen!=g||!slices.Equal(a.bars,bars)||!slices.Equal(a.live(),bars)||!slices.Equal(f.v3Bars,bars){t.Fatal("history mutated")}
	a.replay.active=true
	if _,ok:=a.provisionalForDraw(a.bars,now);ok{t.Fatal("replay leak")}
	a.replay.active=false
	a.set.Chart.Type="heikin"
	if _,ok:=a.provisionalForDraw(a.bars,now);ok{t.Fatal("transformed chart leak")}
	a.set.Chart.Type=""
	if _,ok:=a.provisionalForDraw(a.bars,time.UnixMilli(start+15000));ok{t.Fatal("expired")}
	next:=append(slices.Clone(bars),market.Bar{T:start,O:103,H:104,L:101,C:103,V:7})
	a.publishV3Chart(f.ctx,f,v,next,nil)
	// A queued old display ticket cannot override a newer historical label.
	a.publishProvisionalTicket(f.ctx,f,ticket)
	if _,ok:=a.provisionalForDraw(a.bars,now);ok||!slices.Equal(a.bars,next){t.Fatal("history override")}
	a.publishV3Chart(f.ctx,f,v,nil,errors.New("history invalid"))
	a.publishProvisionalTicket(f.ctx,f,ticket)
	if _,ok:=a.provisionalForDraw(bars,now);ok{t.Fatal("quarantined chart leak")}
}
