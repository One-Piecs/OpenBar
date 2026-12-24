package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"candle/market"
	"candle/wave"
)

const chanMonitorMaxSymbols=12
const chanMonitorPoll=60*time.Second
const chanMonitorHistory=800

type chanWatchRequest struct{
	Context chanForecastContext
	Session string
	Feed market.Feed
}

type chanWatchRow struct{
	Symbol,Status,Direction,Source,Session string
	Price float64
	AsOf,Last int64
	Plans [2]chanForecastSnapshot
	Events []chanForecastEvent
}

type chanWatchMonitor struct{
	Key,Interval string
	Scope *market.ChartEndpointScope
	Rows []chanWatchRow
	Cancel context.CancelFunc
	Busy,Notices bool
	Next time.Time
}

func chanWatchSymbols(syms []string)[]string{
	var result []string
	for _,s:=range syms{
		if s==""||slices.Contains(result,s){continue}
		cal:=wave.CalendarForSymbol(s)
		if cal!="24/7"&&!market.HubSupportsSymbol(s){continue}
		result=append(result,s)
		if len(result)==chanMonitorMaxSymbols{break}
	}
	return result
}

func(a *application)chanMonitorKey(syms []string)string{
	return fmt.Sprintf("%q/%s/%t/%t/%s/%s",syms,a.interval,a.set.HubOff,a.set.StocksETH,a.set.Adjustment,a.set.AShareSource)
}

func(a *application)stopChanMonitor(){
	if a.chanMonitor!=nil{
		if a.chanMonitor.Cancel!=nil{a.chanMonitor.Cancel()}
		a.chanMonitor=nil
	}
}

func(a *application)chanMonitorRequests(syms []string,m *chanWatchMonitor)[]chanWatchRequest{
	var out []chanWatchRequest
	for _,sym:=range syms{
		ctx:=chanForecastContext{Market:analysisMarketOf(sym),Symbol:sym,Interval:m.Interval}
		feed:=a.barFeed(sym)
		if market.IsListed(sym){
			c,ok:=feed.(market.ChartFeed)
			if !ok{feed=nil}else{
				ctx.Source="hub"
				ctx.Adjustment=c.ChartAdjustment(sym,m.Interval)
				if ctx.Adjustment!="none"&&ctx.Adjustment!="forward"{feed=nil}else{
					feed=market.PinnedHistory{ChartFeed:c.WithChartAdjustment(ctx.Adjustment).WithChartLowPriority(true).WithChartVendorOHLCV(c.UseVendorOHLCV(sym,m.Interval)),Source:market.ChartHub,Endpoint:m.Scope}
				}
			}
		}else if wave.CalendarForSymbol(sym)!="24/7"{feed=nil}
		out=append(out,chanWatchRequest{ctx,analysisSessionTag(a,sym),feed})
	}
	return out
}

// Only a continuous closed suffix is eligible. Never skip a malformed
// row and splice observations from either side of it.
func chanMonitorClosed(req chanWatchRequest,rows []market.Bar,now int64)([]market.Bar,int64){
	ctx:=req.Context
	var out []market.Bar
	var asOf int64
	for i,b:=range rows{
		if i>0&&b.T<=rows[i-1].T{return nil,0}
		closeAt:=chanForecastAvailableAt(ctx.Symbol,req.Session,ctx.Source,chanForecastBar{Bar:b},ctx.Interval)
		ok:=closeAt>b.T
		if market.IsListed(ctx.Symbol){
			t,v:=chanListedClose(ctx.Symbol,req.Session,ctx.Interval,b.T)
			ok=ok&&v&&t==closeAt&&ctx.Source=="hub"
		}
		if !ok||!chanBarValidOHLCV(b){out=nil;asOf=0;continue}
		if closeAt>now{break}
		if len(out)>0&&!chanBreakoutAdjacent(ctx.Symbol,req.Session,ctx.Source,ctx.Interval,out[len(out)-1],b){out=nil}
		out=append(out,b)
		asOf=closeAt
	}
	return out,asOf
}

func chanMonitorFresh(req chanWatchRequest,asOf,now int64)bool{
	if asOf<=0||asOf>now{return false}
	if market.IsListed(req.Context.Symbol){return !chanListedHigherStale(req.Context.Symbol,req.Session,req.Context.Interval,asOf,now)}
	iv,ok:=intervalOf(req.Context.Interval)
	return ok&&iv.ms>0&&now-asOf<=2*iv.ms
}

func chanMonitorAdvance(row chanWatchRow,prev chanWatchRow,bars []market.Bar,draft chanForecast,now int64)chanWatchRow{
	last:=bars[len(bars)-1]
	// Start a new session baseline after failed requests, lost history or
	// a change of input identity. No notifications from historical backfill.
	same:=prev.Status=="ready"&&prev.Symbol==row.Symbol&&prev.Source==row.Source&&prev.Session==row.Session
	for i,side:=range []string{"long","short"}{
		s:=prev.Plans[i]
		usable:=same&&s.valid()
		if usable&&!s.terminal(){
			at:=slices.IndexFunc(bars,func(b market.Bar)bool{return b.T==s.Through})
			if at<0||at<len(s.Tail)-1{usable=false}else{
				for j,b:=range s.Tail{if savedBarFrom(bars[at-len(s.Tail)+1+j])!=b{usable=false;break}}
			}
			if usable{
				n:=len(s.Events)
				s.resume(bars)
				for _,e:=range s.Events[n:]{
					if e.Bar.T==last.T&&last.T>prev.Last&&(e.Kind=="condition-met"||e.Kind=="target1"||e.Kind=="ended"&&(e.Reason=="stop"||e.Reason=="target"||e.Reason=="expired")){
						row.Events=append(row.Events,e)
					}
				}
			}
		}
		if (!usable||s.terminal()&&last.T>s.Forecast.LastClosedTime)&&draft.Direction==side&&draft.LastClosedTime==last.T{
			s,usable=newChanForecastSnapshot(draft,side,bars,false, false,now,chanForecastSnapshot{})
		}
		if usable{row.Plans[i]=s}
	}
	row.Last=last.T
	return row
}

func loadChanMonitor(ctx context.Context,req chanWatchRequest,prev chanWatchRow,clock int64)chanWatchRow{
	fc:=req.Context
	row:=chanWatchRow{Symbol:fc.Symbol,Source:fc.Source,Session:req.Session,Status:"unavailable",Direction:"neutral"}
	if req.Feed==nil{return row}
	request,cancel:=context.WithTimeout(ctx,8*time.Second)
	defer cancel()
	now:=time.Now().UnixMilli()+clock
	raw,err:=req.Feed.Klines(request,fc.Symbol,fc.Interval,now,chanMonitorHistory)
	if err!=nil||request.Err()!=nil{row.Status="error";return row}
	bars,asOf:=chanMonitorClosed(req,raw,now)
	row.AsOf=asOf
	if len(bars)<35{return row}
	row.Price=bars[len(bars)-1].C
	if !chanMonitorFresh(req,asOf,now){row.Status="stale";return row}
	fc.AsOf=asOf
	higher:=chanValidationHigherInput{Interval:chanHigherInterval(fc.Market,fc.Symbol,fc.Interval)}
	higher.Rows=deriveChanValidationHigher(bars,fc,higher.Interval)
	h:=newChanValidationHigher(higher,fc,req.Session,false)(asOf)
	fbars:=make([]chanForecastBar,len(bars))
	for i,b:=range bars{fbars[i]=chanForecastBar{Bar:b}}
	draft:=buildChanForecastWithClock(fbars,chanValidationAnalysis(bars,fc,false,h),fc,func(b chanForecastBar,iv string)int64{return chanForecastAvailableAt(fc.Symbol,req.Session,fc.Source,b,iv)})
	if draft.Status!="ready"{return row}
	row.Status,row.Direction="ready",draft.Direction
	return chanMonitorAdvance(row,prev,bars,draft,time.Now().UnixMilli()+clock)
}
