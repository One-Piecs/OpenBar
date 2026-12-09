package main

import(
	"context"
	"sync/atomic"
	"time"

	"candle/market/v3feed"
)

var provisionalSSEBudget liveSessionBudget

// One optional process-local reader. It owns its transport and state, not
// the chart checkpoint. A one-slot latest-state mailbox bounds backpressure
// while historical IO is in flight. No goroutine mutates GUI state.
func startProvisionalSSE(ctx context.Context,v v3ChartFeed,ref v3feed.Dataset,revoked *atomic.Bool,notify func())(<-chan v3feed.ProvisionalState,func()){
	return startProvisionalSSEWithBudget(ctx,v,ref,revoked,notify,&provisionalSSEBudget)
}
func startProvisionalSSEWithBudget(ctx context.Context,v v3ChartFeed,ref v3feed.Dataset,revoked *atomic.Bool,notify func(),budget *liveSessionBudget)(<-chan v3feed.ProvisionalState,func()){
	stop:=func(){}
	if revoked==nil||revoked.Load(){return nil,stop}
	// One notification per feed, never join a UI dispatch from reader teardown.
	markRevoked:=func(){if revoked.CompareAndSwap(false,true)&&notify!=nil{go notify()}}
	if ctx.Err()!=nil{markRevoked();return nil,stop}
	release,_,_:=budget.reserve(time.Now(),provisionalSessionPolicy())
	if release==nil{markRevoked();return nil,stop}
	ctx,cancel:=context.WithCancel(ctx)
	ch:=make(chan v3feed.ProvisionalState,1)
	done:=make(chan struct{})
	go func(){
		defer close(done)
		defer close(ch)
		defer release()
		defer markRevoked()
		c,e:=v3feed.New(v.base,v.token,1);if e!=nil{return}
		defer c.Close()
		_ = c.WatchProvisionalSSE(ctx,ref,func(state v3feed.ProvisionalState){
			// Publish the terminal veto before touching the history mailbox.
			// It is sticky for the lifetime of this feed, including queued UI tickets.
			if state.Terminal(){markRevoked()}
			select{case <-ch:default:}
			select{case ch<-state:case <-ctx.Done():}
		})
	}()
	return ch,func(){markRevoked();cancel();<-done}
}
