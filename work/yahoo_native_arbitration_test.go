package main

import(
	"testing"
	"time"
	"candle/market"
)
func TestYahooOutlineSourceAndRequestWatermark(t *testing.T){
	at:=int64(1800000000000)
	now:=time.UnixMilli(at+10000)
	s:=market.YahooQuoteRange{Ticker:"AAPL",Minute:at,First:100,High:105,Low:98,Last:103,Samples:4,EventAt:at+9000,ReceivedAt:at+9500}
	bars:=[]market.Bar{{T:at-60000,C:100}}
	var tail yahooHTTPtail
	tail.accept(market.YahooHTTPSource,at-60000,at+1000)
	if i,ok:=yahooOutlineIndex(tail,s,"AAPL",bars,now);!ok||i!=1{t.Fatal(i,ok)}
	tail.accept(market.YahooBackupSource,at,at+2000)
	if _,ok:=yahooOutlineIndex(tail,s,"AAPL",bars,now);ok{t.Fatal("backup mixed with WS")}
	bars=append(bars,market.Bar{T:at,C:101})
	tail.accept(market.YahooHTTPSource,at,at+8000)
	if i,ok:=yahooOutlineIndex(tail,s,"AAPL",bars,now);!ok||i!=1{t.Fatal(i,ok)}
	tail.accept(market.YahooHTTPSource,at,at+9500)
	if _,ok:=yahooOutlineIndex(tail,s,"AAPL",bars,now);ok{t.Fatal("stale sample")}
	tail.accept(market.YahooHTTPSource,at,at+8000)
	if tail.requestAt!=at+9500{t.Fatal("request regression")}
	if s.High!=105||s.Low!=98||bars[1].C!=101{t.Fatal("input mutated")}
}
func TestMissingFeedRowsDoNotOverwriteNewerLiveBars(t *testing.T){
	current:=[]market.Bar{{T:60000,H:105},{T:180000,H:110}}
	repair:=[]market.Bar{{T:60000,H:100},{T:120000,H:102},{T:120000,H:103},{T:180000,H:104}}
	got:=missingFeedRows(current,repair)
	if len(got)!=1||got[0].T!=120000||current[0].H!=105||current[1].H!=110{t.Fatal(got,current)}
}
