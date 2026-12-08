package main

import(
	"context"
	"os"
	"errors"
	"io"
	"syscall"
	"time"

	"candle/market"
	"github.com/egoist/mygo/ui"
	"github.com/coder/websocket"
)
func yahooNativeEnabled()bool{return os.Getenv("OPENBAR_ALLOW_YAHOO_WS")=="1"}
var yahooNativeBudget liveSessionBudget

func(a *application)startYahooNativeQuote(ctx context.Context,f *sharedFeed,y market.Yahoo,sym string){
	a.spawn(func(){
		_ = runQuoteDisplaySampler(ctx,250*time.Millisecond,a.post,func(v market.YahooQuoteRange){
			if ctx.Err()==nil&&a.feeds[f.key]==f{f.yahooQuoteRange=v}
		},func(offer func(market.YahooQuoteRange))error{
			renew:=liveRenewalEnabled()
			runLiveSessionsClassified(ctx,&yahooNativeBudget,yahooSessionPolicy(renew),func()liveSessionEnd{
				var state market.YahooQuoteRange
				heard:=false
				e:=y.WatchNativeQuote(ctx,sym,func(q market.YahooPriceSample){
					if state.Observe(q,time.Now()){heard=true}
					offer(state)
				})
				offer(market.YahooQuoteRange{})
				if !heard||ctx.Err()!=nil{return liveStop}
				if websocket.CloseStatus(e)==websocket.StatusNormalClosure||errors.Is(e,context.DeadlineExceeded){return liveRenew}
				// Only explicit network interruption after a valid sample.
				// Never retry invalid protobuf, policy or status errors.
				if renew&&(errors.Is(e,io.ErrUnexpectedEOF)||errors.Is(e,syscall.ECONNRESET)){return liveInterrupted}
				return liveStop
			})
			return nil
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
	return liveOverlayIndex(bars,s.Minute,s.EventAt>t.requestAt)
}

func(a *application)drawYahooNativeSample(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32){
	f:=a.share
	if !a.liveOverlayAllowed(bars){return}
	if _,ok:=f.feed.(market.Yahoo);!ok{return}
	in,ok:=market.InstrumentOf(a.symbol);if !ok{return}
	s:=f.yahooQuoteRange
	i,ok:=yahooOutlineIndex(f.yahooTail,s,in.Ticker,bars,time.Now());if !ok{return}
	drawLiveSampleRange(p,r,k,bars,i,x,y,s.First,s.High,s.Low,s.Last,"Yahoo WS samples")
}
