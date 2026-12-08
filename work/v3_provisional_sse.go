package main

import(
	"context"
	"time"

	"candle/market/v3feed"
)

var provisionalSSEBudget liveSessionBudget

// One optional process-local reader. It owns its transport and state, not
// the chart checkpoint. A one-slot latest-state mailbox bounds backpressure
// while historical IO is in flight. No goroutine mutates GUI state.
func startProvisionalSSE(ctx context.Context,v v3ChartFeed,ref v3feed.Dataset)(<-chan v3feed.ProvisionalState,func()){
	stop:=func(){}
	if ctx.Err()!=nil{return nil,stop}
	release,_,_:=provisionalSSEBudget.reserve(time.Now(),provisionalSessionPolicy())
	if release==nil{return nil,stop}
	ctx,cancel:=context.WithCancel(ctx)
	ch:=make(chan v3feed.ProvisionalState,1)
	done:=make(chan struct{})
	go func(){
		defer close(done)
		defer close(ch)
		defer release()
		c,e:=v3feed.New(v.base,v.token,1);if e!=nil{return}
		defer c.Close()
		_ = c.WatchProvisionalSSE(ctx,ref,func(state v3feed.ProvisionalState){
			select{case <-ch:default:}
			select{case ch<-state:case <-ctx.Done():}
		})
	}()
	return ch,func(){cancel();<-done}
}
