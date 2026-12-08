package main

import (
	"testing"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

func TestV3DisplayQuotesAreNotExecutionQuotes(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2=false,false
	sym:="US:AAPL"
	now:=time.Now().UnixMilli()
	a.quotes[sym]=market.Ticker{Symbol:sym,Last:999,Open:999}
	a.v3DisplayQuotes=map[string]v3feed.Quote{sym:{Symbol:"AAPL.US",Last:"100",PrevClose:"95",EventAt:now-1000,ReceivedAt:now-500,Session:"unknown",Quality:"unknown"}}
	q,ok:=a.displayQuote(sym)
	if !ok||q.Last!=100||q.Open!=0||a.quotes[sym].Last!=999{t.Fatal(q,ok)}
	v:=a.v3DisplayQuotes[sym]
	v.Session="regular"
	a.v3DisplayQuotes[sym]=v
	if q,ok=a.displayQuote(sym);!ok||q.Open!=95{t.Fatal(q,ok)}
	v.EventAt=now-100000
	a.v3DisplayQuotes[sym]=v
	if _,ok=a.displayQuote(sym);ok{t.Fatal("stale quote displayed")}
	a.set.HubV2=true
	if q,ok=a.displayQuote(sym);!ok||q.Last!=999{t.Fatal("legacy route changed")}
}
