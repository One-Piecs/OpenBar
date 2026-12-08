package main

import(
	"context"

	"candle/market/v3feed"
)

// Only accessed by the GUI thread. The identity includes the actual
// route, credential and renewal policy, not the legacy watchlist contents.
// Do not log this key. A finished watch remains owned until the route
// changes, so unrelated watchlist edits cannot reset exhausted budgets.
type quoteWatchKey struct{
	symbol,base,token string
	renew bool
}
type quoteWatchOwner struct{
	key quoteWatchKey
	cancel context.CancelFunc
}
func(o *quoteWatchOwner) stop(){
	if o.cancel!=nil{o.cancel()}
	*o=quoteWatchOwner{}
}
func(o *quoteWatchOwner) reconcile(key quoteWatchKey)(context.Context,bool){
	if key.symbol==""{o.stop();return nil,false}
	if o.cancel!=nil&&o.key==key{return nil,false}
	o.stop()
	ctx,cancel:=context.WithCancel(context.Background())
	o.key,o.cancel=key,cancel
	return ctx,true
}
func(a *application) stopQuoteWatch(){
	a.v3QuoteWatch.stop()
	clear(a.v3DisplayQuotes)
	a.v3QuotePreview=v3feed.QuoteMinutePreview{}
}
func(a *application) syncQuoteWatch(){
	sym:=a.activeCell().symbol
	if !v3QuoteSSEEnabled()||!a.useV3Hub(sym){
		a.stopQuoteWatch()
		return
	}
	if _,e:=v3ChartSymbol(sym);e!=nil{a.stopQuoteWatch();return}
	v:=newV3ChartFeed(false)
	key:=quoteWatchKey{symbol:sym,base:v.base,token:v.token,renew:liveRenewalEnabled()}
	ctx,changed:=a.v3QuoteWatch.reconcile(key)
	if !changed{return}
	clear(a.v3DisplayQuotes)
	a.v3QuotePreview=v3feed.QuoteMinutePreview{}
	a.startV3QuoteSSE(ctx,sym)
}
