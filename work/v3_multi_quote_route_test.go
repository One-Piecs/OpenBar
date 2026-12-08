package main

import (
	"slices"
	"testing"
	"time"
	"candle/market/v3feed"
)
func TestWeightedQuoteBudget(t *testing.T){
	var b liveSessionBudget
	now:=time.Unix(1800000000,0)
	p:=quoteSessionPolicy(false);p.units=3
	r,_,_:=b.reserve(now,p);if r==nil{t.Fatal("first")};r()
	p.units=2
	if r,_,terminal:=b.reserve(now.Add(time.Minute),p);r!=nil||!terminal||b.starts!=3{t.Fatal("partial charge")}
	p.units=1
	r,_,_ = b.reserve(now.Add(time.Minute),p);if r==nil{t.Fatal("remaining")};r()
	if b.starts!=4{t.Fatal(b.starts)}
	var hourly liveSessionBudget
	p=quoteSessionPolicy(true);p.units=4
	for i:=0;i<3;i++{r,_,_:=hourly.reserve(now.Add(time.Duration(i)*time.Minute),p);if r==nil{t.Fatal(i)};r()}
	if r,_,terminal:=hourly.reserve(now.Add(3*time.Minute),p);r!=nil||!terminal{t.Fatal("weighted hourly cap")}
}
func TestQuoteWatchVisibleSetAndIndependentSnapshots(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2=false,false
	a.cells=[]*cell{{symbol:"US:AAPL"},{symbol:"US:MSFT"},{symbol:"US:AAPL"}}
	a.active=0
	// Use the application's actual layout names via a known multi-cell layout.
	// The selection helper must never subscribe a parked cell.
	if got:=a.quoteWatchSymbols(false);!slices.Equal(got,[]string{"US:AAPL"}){t.Fatal(got)}
	// Verify aggregation independently of the active-cell layout.
	now:=time.Now()
	q:=v3feed.Quote{Symbol:"AAPL.US",Last:"100",EventAt:now.UnixMilli(),ReceivedAt:now.UnixMilli(),Session:"regular",Quality:"unknown",Source:"longbridge"}
	var b quoteDisplayBatch
	b.observe(q,now);first:=b.snapshot()
	q.Symbol="MSFT.US";q.Last="200";b.observe(q,now)
	if len(first.quotes)!=1||len(b.quotes)!=2||first.quotes["AAPL.US"].Last!="100"{t.Fatal(first,b)}
	k:=quoteWatchKey{symbol:"US:AAPL,US:MSFT",multi:true}
	ctx,_:=a.v3QuoteWatch.reconcile(k)
	names:=map[string]string{"AAPL.US":"US:AAPL","MSFT.US":"US:MSFT"}
	a.adoptQuoteBatch(ctx,k,names,b.snapshot())
	if len(a.v3DisplayQuotes)!=2||len(a.v3QuotePreviews)!=2{t.Fatal(a.v3DisplayQuotes)}
	a.active=1
	if a.quotePreviewFor("US:AAPL").Symbol!="AAPL.US"||a.quotePreviewFor("US:MSFT").Symbol!="MSFT.US"{t.Fatal("mixed previews")}
	a.adoptQuoteBatch(ctx,k,names,quoteDisplayBatch{})
	if len(a.v3DisplayQuotes)!=0||len(a.v3QuotePreviews)!=0{t.Fatal("revocation")}
	a.v3QuoteWatch.stop()
	a.adoptQuoteBatch(ctx,k,names,b.snapshot())
	if len(a.v3DisplayQuotes)!=0{t.Fatal("revoked owner adopted")}
}
