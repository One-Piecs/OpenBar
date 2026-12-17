package main

import(
	"context"
	"slices"
	"sync"
	"time"

	"candle/market"
)

// Compare charts share the provider boundary, but never send trading
// signals. Only the UI thread reads/writes cs.marketSource or cs.Bars.
func(a *application)followPinnedCompare(ctx context.Context,lb market.ChartFeed,sym,iv string,cs *compareSeries,alive func()bool,stop context.CancelFunc){
	initialEndpoint := &market.ChartEndpointScope{}
	rows,source,err:=lb.ChartSeed(market.WithDemandReason(initialEndpoint.Context(ctx),market.DemandCompare),sym,iv)
	if ctx.Err()!=nil{return}
	if err!=nil{
		a.post(func(){if alive(){cs.Loading=false;cs.Err=shorten(errText(err),120);stop();cs.stop=nil;cs.ctx=nil}})
		return
	}
	var mu sync.Mutex
	var epoch *marketSourceEpoch
	seed:=func(s market.ChartSource,bars []market.Bar,_ bool,endpoint *market.ChartEndpointScope){
		mu.Lock()
		defer mu.Unlock()
		if s != market.ChartHub { endpoint = nil }
		token:= &marketSourceEpoch{source:s,endpoint:endpoint}
		epoch=token
		a.post(func(){
			if !alive(){return}
			cs.marketSource=token
			cs.Bars=slices.Clone(bars)
			cs.Loading,cs.Older,cs.AtStart=false,false,len(bars)<1000
			cs.Err=""
		})
	}
	seed(source,rows,true,initialEndpoint)
	apply:=func(token *marketSourceEpoch,bars []market.Bar,rev uint64){
		a.post(func(){
			if !alive()||cs.marketSource!=token||!token.endpointCurrent(){return}
			safe:=token.watermark.safe(bars,rev)
			if len(safe)>0{cs.Bars,_=merge(cs.Bars,safe)}
		})
	}
	repair:=make(chan struct{},1)
	requestRepair:=func(){select{case repair<-struct{}{}:default:}}
	go func(){
		tick:=time.NewTicker(time.Minute)
		defer tick.Stop()
		for{
			select{case <-ctx.Done():return;case <-tick.C:case <-repair:}
			mu.Lock()
			token,rev:=epoch,epoch.watermark.version()
			mu.Unlock()
			if token.source!=market.ChartHub{continue}
			query,cancel:=context.WithTimeout(token.endpoint.Context(ctx),20*time.Second)
			got,err:=lb.FreshKlines(market.WithDemandReason(query,market.DemandCompare),sym,iv,200)
			cancel()
			if err==nil&&len(got)>0&&ctx.Err()==nil{
				// Do not splice a disjoint page into the retained compare history.
				a.post(func(){
					if !alive()||cs.marketSource!=token||!token.endpointCurrent(){return}
					if !marketRecoveryOverlaps(cs.Bars,got){cs.Bars=slices.Clone(got);cs.AtStart=len(got)<1000;return}
					safe:=token.watermark.safe(got,rev)
					if len(safe)>0{cs.Bars,_=merge(cs.Bars,safe)}
				})
			}
		}
	}()
	for ctx.Err()==nil{
		mu.Lock()
		current,endpoint:=epoch.source,epoch.endpoint
		mu.Unlock()
		_ = lb.StreamChart(ctx,sym,iv,current,market.ChartStreamHooks{
			Endpoint: endpoint,
			Bar:func(s market.ChartSource,b market.Bar,_ bool,_ int64){
				mu.Lock()
				defer mu.Unlock()
				if epoch.source!=s||ctx.Err()!=nil||!epoch.endpointCurrent(){return}
				epoch.watermark.mark(b.T)
				apply(epoch,[]market.Bar{b},epoch.watermark.version())
			},
			SwitchEpoch:seed,
			Repair:requestRepair,
			Correction:func(bars []market.Bar){
				mu.Lock();defer mu.Unlock()
				if epoch.source!=market.ChartHub||ctx.Err()!=nil||!epoch.endpointCurrent(){return}
				for _,b:=range bars{epoch.watermark.mark(b.T)}
				apply(epoch,bars,epoch.watermark.version())
			},
			Integrity:func(market.CandleIntegrityNotice){requestRepair()},
		})
		select{case <-ctx.Done():return;case <-time.After(3*time.Second):}
		requestRepair()
	}
}
