package main

import(
	"testing"
	"time"
)

func TestQuoteWatchOwnerRetainsSameRouteAndRevokesReplacement(t *testing.T){
	var o quoteWatchOwner
	k:=quoteWatchKey{symbol:"US:AAPL",base:"http://127.0.0.1:44131",token:"synthetic"}
	ctx,changed:=o.reconcile(k)
	if !changed||ctx==nil{t.Fatal("first owner")}
	if c,changed:=o.reconcile(k);c!=nil||changed||ctx.Err()!=nil{t.Fatal("unrelated edit restarted")}
	k.symbol="US:MSFT"
	next,changed:=o.reconcile(k)
	if !changed||ctx.Err()==nil||next.Err()!=nil{t.Fatal("symbol change")}
	k.renew=true
	last,changed:=o.reconcile(k)
	if !changed||next.Err()==nil||last.Err()!=nil{t.Fatal("policy change")}
	o.reconcile(quoteWatchKey{})
	if last.Err()==nil||o.cancel!=nil{t.Fatal("disable")}
}
func TestLiveInterruptedBackoff(t *testing.T){
	for n,want:=range []time.Duration{time.Minute,time.Minute,2*time.Minute,4*time.Minute,4*time.Minute}{
		if got:=liveRetryDelay(time.Minute,n);got!=want{t.Fatal(n,got,want)}
	}
}
