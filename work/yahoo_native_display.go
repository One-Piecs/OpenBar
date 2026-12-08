package main

import(
	"context"
	"os"
	"sync"
	"time"

	"candle/market"
	"github.com/egoist/mygo/ui"
)
func yahooNativeEnabled()bool{return os.Getenv("OPENBAR_ALLOW_YAHOO_WS")=="1"}
var yahooNativeBudget struct{sync.Mutex;active bool;starts int}
func reserveYahooNative()bool{
	yahooNativeBudget.Lock();defer yahooNativeBudget.Unlock()
	if yahooNativeBudget.active||yahooNativeBudget.starts>=4{return false}
	yahooNativeBudget.active=true;yahooNativeBudget.starts++;return true
}
func releaseYahooNative(){yahooNativeBudget.Lock();defer yahooNativeBudget.Unlock();yahooNativeBudget.active=false}

func(a *application)startYahooNativeQuote(ctx context.Context,f *sharedFeed,y market.Yahoo,sym string){
	if !reserveYahooNative(){return}
	a.spawn(func(){
		defer releaseYahooNative()
		var state market.YahooQuoteRange
		publish:=func(v market.YahooQuoteRange){a.post(func(){if ctx.Err()==nil&&a.feeds[f.key]==f{f.yahooQuoteRange=v}})}
		defer publish(market.YahooQuoteRange{})
		var last time.Time
		_ = y.WatchNativeQuote(ctx,sym,func(q market.YahooPriceSample){
			now:=time.Now()
			ok:=state.Observe(q,now)
			if ok&&now.Sub(last)<250*time.Millisecond{return}
			last=now;publish(state)
		})
	})
}

// Separate raw quote marker. Never join extrema or volume into HTTP bars:
// the HTTP feed can use a fallback source, and no coverage/finality is
// implied by a Yahoo sample. No autoscale, hit-test or analysis input.
func(a *application)drawYahooNativeSample(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32){
	f:=a.share
	if f==nil||a.feeds[f.key]!=f||f.ctx.Err()!=nil||a.loading||a.err!=""||a.replay.active||a.replay.picking||a.eth()||a.interval!="1m"||len(bars)==0{return}
	if a.set.Chart.Type!=""&&a.set.Chart.Type!="hollow"{return}
	if _,ok:=f.feed.(market.Yahoo);!ok{return}
	in,ok:=market.InstrumentOf(a.symbol);if !ok{return}
	s:=f.yahooQuoteRange
	if !s.Visible(in.Ticker,time.Now()){return}
	i:=len(bars)-1
	if s.Minute==bars[i].T+60000{i++}else if s.Minute!=bars[i].T{return}
	// For a same-minute HTTP bar, do not draw an apparent second wick
	// over the history body. The marker remains a separate price tick.
	xx:=x(i)+5
	at:=y(s.Last)
	if xx-3<r.X||xx+3>r.X+r.W||at<r.Y+10||at>r.Y+r.H-10{return}
	p.Line(xx-3,at,xx+3,at,2,k.amber)
	label(p,xx,min(r.Y+r.H-10,max(r.Y+10,at-10)),span("Yahoo WS quote",10,k.amber,600),alignCenter)
}
