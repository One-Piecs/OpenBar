package main

import (
	"testing"
	"time"

	"candle/market"
)

func chanTimeFixture(t *testing.T,s string)int64{
	t.Helper()
	got,err:=time.Parse(time.RFC3339,s)
	if err!=nil{t.Fatal(err)}
	return got.UnixMilli()
}

func TestChanListedHigherClock(t *testing.T){
	for _,tc:=range []struct{symbol,session,iv,open,close string}{
		{"US:AAPL","rth","1h","2024-11-27T15:30:00-05:00","2024-11-27T16:00:00-05:00"},
		{"US:AAPL","eth","1h","2026-12-07T21:00:00-05:00","2026-12-07T22:00:00-05:00"},
		{"SSE:600519","default","1h","2024-11-27T11:00:00+08:00","2024-11-27T11:30:00+08:00"},
		{"HKEX:00700","default","1h","2024-11-27T11:30:00+08:00","2024-11-27T12:00:00+08:00"},
	}{
		open,want:=chanTimeFixture(t,tc.open),chanTimeFixture(t,tc.close)
		got,ok:=chanListedClose(tc.symbol,tc.session,tc.iv,open)
		if !ok||got!=want{t.Fatalf("%s %s close=%d want=%d",tc.symbol,tc.iv,got,want)}
		b:=chanForecastBar{Bar:market.Bar{T:open}}
		if chanForecastAvailableAt(tc.symbol,tc.session,"hub",b,tc.iv)!=want{t.Fatal("forecast and higher cutoff disagree")}
		if chanForecastAvailableAt(tc.symbol,tc.session,"fallback",b,tc.iv)!=chanBarAvailableAt(b,tc.iv){t.Fatal("legacy clock changed")}
	}
	if _,ok:=chanListedClose("US:AAPL","eth","1h",chanTimeFixture(t,"2026-12-07T20:00:00-05:00"));ok{t.Fatal("maintenance bar accepted")}
}

func TestChanListedHigherFreshness(t *testing.T){
	for _,tc:=range []struct{symbol,session,iv,from,to string;stale bool}{
		{"US:AAPL","rth","1h","2024-11-29T13:00:00-05:00","2024-12-02T10:30:00-05:00",false},
		{"US:AAPL","rth","1h","2024-11-29T13:00:00-05:00","2024-12-02T12:30:00-05:00",true},
		{"SSE:600519","default","1h","2024-11-27T11:30:00+08:00","2024-11-27T14:00:00+08:00",false},
		{"US:AAPL","eth","1h","2026-12-07T20:00:00-05:00","2026-12-07T22:00:00-05:00",false},
	}{
		if got:=chanListedHigherStale(tc.symbol,tc.session,tc.iv,chanTimeFixture(t,tc.from),chanTimeFixture(t,tc.to));got!=tc.stale{t.Fatalf("%+v stale=%t",tc,got)}
	}
}

func TestChanListedHigherPinsAppliedSource(t *testing.T){
	a:=testApp()
	a.waveFeed=nil
	a.set.HubOff=false
	a.symbol,a.interval="US:AAPL","1h"
	if a.chanListedHigherFeed(a.symbol,"none")!=nil{t.Fatal("unseeded route accepted")}
	epoch:=a.share.beginMarketSourceAt(market.ChartHub,&market.ChartEndpointScope{})
	a.cell.marketSource=epoch
	f,ok:=a.chanListedHigherFeed(a.symbol,"none").(market.PinnedHistory)
	if !ok||f.Endpoint!=epoch.endpoint||f.Source!=market.ChartHub||f.ChartAdjustment(a.symbol,"1d")!="none"{t.Fatalf("pinned primary adjustment not retained: %+v",f)}
	if a.chanListedHigherFeed(a.symbol,"forward")!=nil{t.Fatal("different price basis accepted")}
	a.share.beginMarketSource(market.ChartFallback)
	if a.chanListedHigherFeed(a.symbol,"none")!=nil{t.Fatal("in-flight source switch accepted")}
}

func TestChanListedHigherExcludesDevelopingBar(t *testing.T){
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	var rows []market.Bar
	for d:=time.Date(2024,9,1,9,30,0,0,loc);d.Before(time.Date(2024,11,28,0,0,0,0,loc));d=d.AddDate(0,0,1){
		if _,ok:=chanListedClose("US:AAPL","rth","1d",d.UnixMilli());!ok{continue}
		rows=append(rows,market.Bar{T:d.UnixMilli(),O:100,H:102,L:99,C:101,V:100})
	}
	cut:=chanTimeFixture(t,"2024-11-27T12:00:00-05:00")
	got:=chanListedHigherResult(rows,"US:AAPL","rth","1d",cut,false)
	if got.Status!="ready"||got.Bars!=len(rows)-1||got.AsOf!=chanTimeFixture(t,"2024-11-26T16:00:00-05:00"){t.Fatalf("future daily input or invalid cutoff: %+v",got)}
}
