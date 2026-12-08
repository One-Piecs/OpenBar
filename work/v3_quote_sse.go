package main

import (
	"context"
	"errors"
	"os"
	"time"

	"candle/market/v3feed"
)

func v3QuoteSSEEnabled()bool{return os.Getenv("OPENBAR_V3_ALLOW_QUOTE_SSE")=="1"}

var v3SSEBudget liveSessionBudget

// Single active symbol, no pull fallback. All GUI writes stay display-only.
// Cancellation or any failure revokes the displayed observation.
func (a *application) startV3QuoteSSE(ctx context.Context,sym string){
	if !a.useV3Hub(sym){return}
	symbol,e:=v3ChartSymbol(sym);if e!=nil{return}
	v:=newV3ChartFeed(false)
	a.spawn(func(){
		c,e:=v3feed.New(v.base,v.token,1);if e!=nil{return}
		defer c.Close()
		type displaySample struct{
			quote v3feed.Quote
			preview v3feed.QuoteMinutePreview
		}
		// One mailbox for the entire watch context, not per connection.
		// A queued clear from a previous epoch cannot overwrite a new sample.
		_ = runQuoteDisplaySampler(ctx,250*time.Millisecond,a.post,func(sample displaySample){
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
			runLiveSessions(ctx,&v3SSEBudget,quoteSessionPolicy(liveRenewalEnabled()),func()bool{
				var preview v3feed.QuoteMinutePreview
				heard:=false
				e:=c.WatchQuoteSSE(ctx,symbol,func(q v3feed.Quote){
					heard=true
					preview.Observe(q,time.Now())
					offer(displaySample{quote:q,preview:preview})
				})
				offer(displaySample{})
				// Empty connections and unexpected transport failures do
				// not authorize another provider subscription.
				return heard&&(errors.Is(e,v3feed.ErrQuoteStreamEnded)||errors.Is(e,context.DeadlineExceeded))
			})
			return nil
		})
	})
}
