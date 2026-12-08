package main

import(
	"context"
	"sync"

	"candle/market/v3feed"
)

var provisionalSSEBudget struct{
	sync.Mutex
	active bool
	starts int
}
func reserveProvisionalSSE()bool{
	provisionalSSEBudget.Lock();defer provisionalSSEBudget.Unlock()
	if provisionalSSEBudget.active||provisionalSSEBudget.starts>=4{return false}
	provisionalSSEBudget.active=true;provisionalSSEBudget.starts++
	return true
}
func releaseProvisionalSSE(){
	provisionalSSEBudget.Lock();defer provisionalSSEBudget.Unlock()
	provisionalSSEBudget.active=false
}

// One optional process-local reader. It owns its transport and state, not
// the chart checkpoint. A one-slot latest-state mailbox bounds backpressure
// while historical IO is in flight. No goroutine mutates GUI state.
func startProvisionalSSE(ctx context.Context,v v3ChartFeed,ref v3feed.Dataset)(<-chan v3feed.ProvisionalState,func()){
	stop:=func(){}
	if !reserveProvisionalSSE(){return nil,stop}
	ctx,cancel:=context.WithCancel(ctx)
	ch:=make(chan v3feed.ProvisionalState,1)
	done:=make(chan struct{})
	go func(){
		defer close(done)
		defer close(ch)
		defer releaseProvisionalSSE()
		c,e:=v3feed.New(v.base,v.token,1);if e!=nil{return}
		defer c.Close()
		_ = c.WatchProvisionalSSE(ctx,ref,func(state v3feed.ProvisionalState){
			select{case <-ch:default:}
			select{case ch<-state:case <-ctx.Done():}
		})
	}()
	return ch,func(){cancel();<-done}
}
