package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"candle/market/v3feed"
)

func v3QuoteSSEEnabled()bool{return os.Getenv("OPENBAR_V3_ALLOW_QUOTE_SSE")=="1"}

var v3SSEBudget struct{
	sync.Mutex
	last time.Time
	starts int
	active bool
}
func reserveV3SSE(now time.Time)(ok,exhausted bool){
	v3SSEBudget.Lock();defer v3SSEBudget.Unlock()
	if v3SSEBudget.starts>=4{return false,true}
	if v3SSEBudget.active||(!v3SSEBudget.last.IsZero()&&now.Sub(v3SSEBudget.last)<time.Minute){return false,false}
	v3SSEBudget.starts++
	v3SSEBudget.active=true
	v3SSEBudget.last=now
	return true,false
}
func releaseV3SSE(){v3SSEBudget.Lock();defer v3SSEBudget.Unlock();v3SSEBudget.active=false}

// Single active symbol, no pull fallback. All GUI writes stay display-only.
// Cancellation or any failure revokes the displayed observation.
func (a *application) startV3QuoteSSE(ctx context.Context,sym string){
	if !a.useV3Hub(sym){return}
	symbol,e:=v3ChartSymbol(sym);if e!=nil{return}
	v:=newV3ChartFeed(false)
	a.spawn(func(){
		c,e:=v3feed.New(v.base,v.token,1);if e!=nil{return}
		defer c.Close()
		for session:=0;session<2;session++{
			for{
				if ctx.Err()!=nil{return}
				ok,exhausted:=reserveV3SSE(time.Now())
				if exhausted{return}
				if ok{break}
				select{case <-ctx.Done():return;case <-time.After(time.Second):}
			}
			type displaySample struct{
				quote v3feed.Quote
				preview v3feed.QuoteMinutePreview
			}
			var preview v3feed.QuoteMinutePreview
			e:=func()error{
				defer releaseV3SSE()
				return runQuoteDisplaySampler(ctx,250*time.Millisecond,a.post,func(sample displaySample){
					if ctx.Err()!=nil||a.set.HubV2||a.set.HubOff||a.activeCell().symbol!=sym{return}
					if sample.quote.Symbol==""{
						delete(a.v3DisplayQuotes,sym)
						a.v3QuotePreview=v3feed.QuoteMinutePreview{}
						return
					}
					if a.v3DisplayQuotes==nil{a.v3DisplayQuotes=map[string]v3feed.Quote{}}
					a.v3DisplayQuotes[sym]=sample.quote
					a.v3QuotePreview=sample.preview
				},func(offer func(displaySample))error{
					return c.WatchQuoteSSE(ctx,symbol,func(q v3feed.Quote){
						preview.Observe(q,time.Now())
						offer(displaySample{quote:q,preview:preview})
					})
				})
			}()
			if ctx.Err()!=nil{return}
			// Only a clean end or the bounded local session deadline may
			// restart. Protocol/status failures are terminal.
			if !errors.Is(e,v3feed.ErrQuoteStreamEnded)&&!errors.Is(e,context.DeadlineExceeded){return}
			select{case <-ctx.Done():return;case <-time.After(time.Minute):}
		}
	})
}
