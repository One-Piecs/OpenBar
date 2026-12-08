package main

import(
	"context"
	"math"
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

// Separate raw quote outline: never fabricate a trade candle or merge
// its OHLCV. Only a source-labelled Yahoo HTTP tail admits display.
type yahooHTTPtail struct{
	source string
	minute,requestAt int64
}
func(t *yahooHTTPtail)accept(source string,minute,at int64){
	if source!=market.YahooHTTPSource||minute<=0||at<minute{
		*t=yahooHTTPtail{};return
	}
	if minute<t.minute||at<t.requestAt{return}
	*t=yahooHTTPtail{source:source,minute:minute,requestAt:at}
}
func chartSeedWithSource(ctx context.Context,f market.Feed,sym,iv string)([]market.Bar,string,int64,error){
	at:=time.Now().UnixMilli()
	if y,ok:=f.(market.Yahoo);ok{
		b,s,e:=y.KlinesWithSource(ctx,sym,iv,0,1000);return b,s,at,e
	}
	b,e:=f.Klines(ctx,sym,iv,0,1000);return b,"",at,e
}

// HTTP request start is a conservative display exclusion, NOT the
// provider's trade watermark. A current-minute snapshot may already
// contain all these prices; no historical value is modified.
func yahooOutlineIndex(t yahooHTTPtail,s market.YahooQuoteRange,ticker string,bars []market.Bar,now time.Time)(int,bool){
	if len(bars)==0||t.source!=market.YahooHTTPSource||t.requestAt>now.UnixMilli()||t.minute!=bars[len(bars)-1].T||!s.Visible(ticker,now){return 0,false}
	i:=len(bars)-1
	if s.Minute==t.minute+60000{return i+1,true}
	if s.Minute==t.minute&&s.EventAt>t.requestAt{return i,true}
	return 0,false
}

func(a *application)drawYahooNativeSample(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32){
	f:=a.share
	if f==nil||a.feeds[f.key]!=f||f.ctx.Err()!=nil||a.loading||a.err!=""||a.replay.active||a.replay.picking||a.eth()||a.interval!="1m"||len(bars)==0{return}
	if a.set.Chart.Type!=""&&a.set.Chart.Type!="hollow"{return}
	if _,ok:=f.feed.(market.Yahoo);!ok{return}
	in,ok:=market.InstrumentOf(a.symbol);if !ok{return}
	s:=f.yahooQuoteRange
	i,ok:=yahooOutlineIndex(f.yahooTail,s,in.Ticker,bars,time.Now());if !ok{return}
	for _,v:=range []float64{s.First,s.High,s.Low,s.Last}{if v<=0||math.IsNaN(v)||math.IsInf(v,0){return}}
	if s.High<max(s.First,s.Last)||s.Low>min(s.First,s.Last){return}
	xx:=x(i)
	if i==len(bars)-1{xx+=5}
	top,bot,at:=y(s.High),y(s.Low),y(s.Last)
	if xx-3<r.X||xx+3>r.X+r.W||top<r.Y+10||bot>r.Y+r.H-10{return}
	p.Line(xx,top,xx,bot,1,k.amber)
	p.Line(xx-3,at,xx+3,at,2,k.amber)
	label(p,xx,max(r.Y+10,top-10),span("Yahoo WS samples",10,k.amber,600),alignCenter)
}
