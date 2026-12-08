package main

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"candle/market"
)

func TestQuoteDisplayMailboxCoalescesAndRevokesPendingDelivery(t *testing.T){
	var posts []func()
	var got []int
	m:=quoteDisplayMailbox[int]{post:func(f func()){posts=append(posts,f)},apply:func(v int){got=append(got,v)}}
	m.offer(1);m.flush()
	m.offer(2);m.flush()
	m.offer(3);m.flush()
	if len(posts)!=1{t.Fatal("unbounded UI queue",len(posts))}
	posts[0]();posts=nil
	if !slices.Equal(got,[]int{3}){t.Fatal(got)}
	m.offer(4);m.flush()
	m.close()
	m.offer(5);m.flush()
	if len(posts)!=1{t.Fatal("duplicate terminal delivery",len(posts))}
	posts[0]()
	if !slices.Equal(got,[]int{3,0}){t.Fatal(got)}
}
func TestQuoteDisplaySamplerDeliversTrailingSampleWithoutAnotherEvent(t *testing.T){
	ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);defer cancel()
	seen:=make(chan int,4)
	stop:=errors.New("fixture EOF")
	e:=runQuoteDisplaySampler(ctx,time.Millisecond,func(f func()){f()},func(v int){seen<-v},func(offer func(int))error{
		offer(1)
		select{case v:=<-seen:if v!=1{t.Fatal(v)}
		case <-ctx.Done():t.Fatal("first sample lost")}
		offer(2)
		select{case v:=<-seen:if v!=2{t.Fatal(v)}
		case <-ctx.Done():t.Fatal("trailing sample lost")}
		return stop
	})
	if !errors.Is(e,stop)||<-seen!=0{t.Fatal("terminal state not cleared",e)}
}
func TestLiveOverlaySharedAdmission(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.open("US:AAPL","1m")
	f:=a.share
	bars:=[]market.Bar{{T:60000,C:100}}
	a.publishV3Chart(f.ctx,f,f.feed.(v3ChartFeed),bars,nil)
	for _,typ:=range []string{"","hollow","heikin","renko","bars","line","area","baseline"}{
		a.set.Chart.Type=typ
		if a.liveOverlayAllowed(bars)!=(typ==""||typ=="hollow"){t.Fatal(typ)}
	}
	a.set.Chart.Type=""
	a.replay.picking=true
	if a.liveOverlayAllowed(bars){t.Fatal("picking leak")}
	a.replay.picking=false
	a.replay.active=true
	if a.liveOverlayAllowed(bars){t.Fatal("replay leak")}
	a.replay.active=false
	if i,ok:=liveOverlayIndex(bars,120000,false);!ok||i!=1{t.Fatal(i,ok)}
	if _,ok:=liveOverlayIndex(bars,180000,true);ok{t.Fatal("gap bridged")}
	if _,ok:=liveOverlayIndex(bars,60000,false);ok{t.Fatal("history overwritten")}
	if !validLivePriceRange(100,105,98,103)||validLivePriceRange(100,math.NaN(),98,103)||validLivePriceRange(100,99,98,103){t.Fatal("price shape")}
	f.stop()
	if a.liveOverlayAllowed(bars){t.Fatal("detached overlay")}
}
func TestRepairDuringReplayUsesFullLiveSequence(t *testing.T){
	a:=testApp()
	a.open("US:AAPL","1m")
	full:=[]market.Bar{{T:60000,H:100},{T:180000,H:110}}
	a.bars=slices.Clone(full[:1])
	a.replay=replayState{active:true,full:slices.Clone(full)}
	a.addBars(missingFeedRows(a.live(),[]market.Bar{{T:120000,H:102},{T:180000,H:99}}))
	if len(a.replay.full)!=3||a.replay.full[2].H!=110||len(a.bars)!=1{t.Fatal(a.replay.full,a.bars)}
}
