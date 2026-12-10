package main

import (
	"context"
	"math"
	"time"

	"candle/market"
	"candle/wave"
)

type chanMinuteEvidence struct {
	Status, Reason string
	Price float64
	At int64 // minute opening time, not a trade timestamp
}

func chanMinuteBounds(ctx chanForecastContext,session string,b market.Bar)(int64,int64,bool){
	if ctx.Interval=="1m"||ctx.Interval=="1d"||ctx.Interval=="1w"||ctx.Interval=="1M"{return 0,0,false}
	end:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:b},ctx.Interval)
	if market.IsListed(ctx.Symbol){
		var ok bool
		end,ok=chanListedClose(ctx.Symbol,session,ctx.Interval,b.T)
		if !ok||ctx.Source!="hub"{return 0,0,false}
	}else if wave.CalendarForSymbol(ctx.Symbol)!="24/7"{return 0,0,false}
	if b.T%60000!=0||end%60000!=0||end-b.T<=60000||end-b.T>480*60000{return 0,0,false}
	return b.T,end,true
}

// Entire parent interval must reproduce the observed OHLC. Never infer
// order from partial coverage, duplicates or a same-minute double touch.
func resolveChanMinute(parent market.Bar,rows []market.Bar,start,end int64,long bool,stop,target float64)chanMinuteEvidence{
	if start!=parent.T||end<=start||start%60000!=0||end%60000!=0||!chanBarValidOHLCV(parent)||!chanPositive(stop)||!chanPositive(target)||long&&stop>=target||!long&&stop<=target{return chanMinuteEvidence{Status:"inconsistent-ohlc"}}
	count:=int((end-start)/60000)
	if count>480||count<2{return chanMinuteEvidence{Status:"unsupported-period"}}
	var selected []market.Bar
	for _,b:=range rows{if b.T>=start&&b.T<end{selected=append(selected,b)}}
	if len(selected)!=count{return chanMinuteEvidence{Status:"incomplete-minutes"}}
	hi,lo:=selected[0].H,selected[0].L
	for i,b:=range selected{
		if b.T!=start+int64(i)*60000||!chanBarValidOHLCV(b){return chanMinuteEvidence{Status:"incomplete-minutes"}}
		hi=max(hi,b.H);lo=min(lo,b.L)
	}
	agrees:=func(a,b float64)bool{return math.Abs(a-b)<=1e-9*max(math.Abs(a),math.Abs(b))}
	if !agrees(selected[0].O,parent.O)||!agrees(hi,parent.H)||!agrees(lo,parent.L)||!agrees(selected[len(selected)-1].C,parent.C){return chanMinuteEvidence{Status:"inconsistent-ohlc"}}
	for _,b:=range selected{
		s,t:=b.L<=stop,b.H>=target
		os,ot:=b.O<=stop,b.O>=target
		if !long{s,t=b.H>=stop,b.L<=target;os,ot=b.O>=stop,b.O<=target}
		switch{
		case os:return chanMinuteEvidence{"minute","gap-stop",b.O,b.T}
		case ot:return chanMinuteEvidence{"minute","target",target,b.T}
		case s&&t:return chanMinuteEvidence{Status:"same-minute",At:b.T}
		case s:return chanMinuteEvidence{"minute","stop",stop,b.T}
		case t:return chanMinuteEvidence{"minute","target",target,b.T}
		}
	}
	return chanMinuteEvidence{Status:"untouched"}
}

// Use only an attested current Hub route, including endpoint and basis,
// rather than assuming the configured crypto exchange has never changed.
func(a *application)chanMinuteFeed(ctx chanForecastContext)market.Feed{
	if ctx.Symbol!=a.symbol||ctx.Interval!=a.interval||ctx.Source!="hub"{return nil}
	return a.chanListedHigherFeed(ctx.Symbol,ctx.Adjustment)
}

type chanMinuteLoader struct{
	ctx context.Context
	feed market.Feed
	context chanForecastContext
	session string
	remaining int
	cache map[int64][]market.Bar
	failures map[int64]string
}

func(l *chanMinuteLoader)review(parent market.Bar,long bool,stop,target float64)chanMinuteEvidence{
	if l.ctx!=nil&&l.ctx.Err()!=nil{return chanMinuteEvidence{Status:"cancelled"}}
	start,end,ok:=chanMinuteBounds(l.context,l.session,parent)
	if !ok{return chanMinuteEvidence{Status:"unsupported-period"}}
	if l.feed==nil{return chanMinuteEvidence{Status:"incompatible-source"}}
	if l.cache==nil{l.cache=map[int64][]market.Bar{};l.failures=map[int64]string{}}
	if reason:=l.failures[start];reason!=""{return chanMinuteEvidence{Status:reason}}
	rows,ok:=l.cache[start]
	if !ok{
		if l.remaining<=0{return chanMinuteEvidence{Status:"request-limit"}}
		l.remaining--
		ctx,cancel:=context.WithTimeout(l.ctx,8*time.Second)
		var err error
		rows,err=l.feed.Klines(ctx,l.context.Symbol,"1m",end-1,int((end-start)/60000)+2)
		cancel()
		if err!=nil{l.failures[start]="missing-minutes";return chanMinuteEvidence{Status:"missing-minutes"}}
		l.cache[start]=rows
	}
	return resolveChanMinute(parent,rows,start,end,long,stop,target)
}

func chanJournalAmbiguous(r chanForecastSnapshot)(market.Bar,bool){
	if r.Reason!="stop-target-same-bar"||r.Ended<=0{return market.Bar{},false}
	triggered:=false
	for _,e:=range r.Events{
		if e.Kind=="condition-met"&&e.Bar.T<r.Ended{triggered=true}
		if e.Kind=="ended"&&e.Bar.T==r.Ended&&triggered{return e.Bar.toMarketBar(),true}
	}
	return market.Bar{},false
}
