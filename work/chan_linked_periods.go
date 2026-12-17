package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"candle/market"
	"candle/wave"
)

var chanLinkedPeriods = [...]string{"1h","4h","1d"}

type chanLinkedPeriod struct {
	Interval string
	Bars []market.Bar
	Status string
}

type chanLinkedState struct {
	Open,Busy bool
	Key string
	Epoch *marketSourceEpoch
	LoadedAt int64
	Rows [3]chanLinkedPeriod
	Cache [3]chanLinkedCache
}

type chanLinkedCache struct {
	Set bool
	Cutoff int64
	Hash uint64
	Old bool
	Value chanLinkedObservation
	OK bool
}

// Loaded history is immutable between explicit refreshes. A forming
// candle in that response must never become "closed" by wall-clock alone.
func (s *chanLinkedState) observation(i int, rows []market.Bar, ctx chanForecastContext, session, period string, cut int64, old, primary bool) (chanLinkedObservation,bool) {
	if !primary {
		if s.LoadedAt<=0 { return chanLinkedObservation{},false }
		cut=min(cut,s.LoadedAt)
	}
	var hash uint64
	if primary { hash=analysisBarsHash(rows) }
	c:=&s.Cache[i]
	if !c.Set||c.Cutoff!=cut||c.Hash!=hash||c.Old!=old {
		value,ok:=chanLinkedAt(rows,ctx,session,period,cut,old)
		*c=chanLinkedCache{Set:true,Cutoff:cut,Hash:hash,Old:old,Value:value,OK:ok}
	}
	return c.Value,c.OK
}

type chanLinkedObservation struct {
	Bar market.Bar
	AsOf int64
	Direction int
	HasPen bool
}

// At a shared instant, use only a completed and continuous historical
// prefix. Never reuse a structure calculated on a peer's later candles.
func chanLinkedAt(rows []market.Bar,ctx chanForecastContext,session,period string,cutoff int64,old bool)(chanLinkedObservation,bool){
	var prefix []market.Bar
	var asOf int64
	for i,b:=range rows{
		if i>0&&b.T<=rows[i-1].T{return chanLinkedObservation{},false}
		if b.T>=cutoff{break}
		end:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:b},period)
		if market.IsListed(ctx.Symbol){
			t,ok:=chanListedClose(ctx.Symbol,session,period,b.T)
			if !ok||ctx.Source!="hub"||t!=end{prefix=nil;continue}
		}
		if end<=b.T||!chanBarValidOHLCV(b){prefix=nil;continue}
		if end>cutoff{break}
		if len(prefix)>0&&!chanBreakoutAdjacent(ctx.Symbol,session,ctx.Source,period,prefix[len(prefix)-1],b){prefix=nil}
		prefix=append(prefix,b)
		asOf=end
	}
	if len(prefix)==0{return chanLinkedObservation{},false}
	o:=chanLinkedObservation{Bar:prefix[len(prefix)-1],AsOf:asOf}
	ch:=analyzeChan(prefix,old)
	for i:=len(ch.Pens)-1;i>=0;i--{
		p:=ch.Pens[i]
		if p.Confirmed&&p.Known<len(prefix){o.HasPen=true;o.Direction=-1;if p.To.Price>p.From.Price{o.Direction=1};break}
	}
	return o,true
}

func(a *application) chanLinkedContext()(chanForecastContext,string,string,bool){
	scope,source,basis:=a.chanMarketIdentity()
	ctx:=chanForecastContext{Market:analysisMarketOf(a.symbol),Symbol:a.symbol,Interval:a.interval,Source:source,Adjustment:basis}
	session:=analysisSessionTag(a,a.symbol)
	key:=fmt.Sprintf("%d/%d/%s/%s/%s/%s/%s/%t",a.gen,a.analysisReplayGen,a.symbol,a.interval,scope,session,basis,a.replay.active)
	trusted:=source=="hub"&&market.IsListed(a.symbol)||source==""&&!market.IsListed(a.symbol)&&wave.CalendarForSymbol(a.symbol)=="24/7"
	return ctx,session,key,trusted
}

func(a *application) chanLinkedCutoff(ctx chanForecastContext,session string)int64{
	bars:=a.chanClosedInput()
	if len(bars)==0{return 0}
	b:=bars[len(bars)-1]
	cut:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:b},ctx.Interval)
	if market.IsListed(ctx.Symbol){
		end,ok:=chanListedClose(ctx.Symbol,session,ctx.Interval,b.T)
		if !ok||end!=cut{return 0}
	}
	if !a.replay.active{
		cut=min(cut,time.Now().UnixMilli()+a.clock)
	}
	// The native crosshair is a bar opening label. Use it conservatively
	// as an instant, not the end of that candle (which could be future).
	if a.cross.from!=nil&&a.cross.from.symbol==ctx.Symbol&&a.cross.t>0{
		cut=min(cut,a.cross.t)
	}
	return cut
}

func(a *application) loadChanLinked(s *series,ctx chanForecastContext,session,key string){
	if s.linked.Busy{return}
	bars:=a.chanClosedInput()
	if len(bars)==0{return}
	cut:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:bars[len(bars)-1]},ctx.Interval)
	if !a.replay.active{cut=min(cut,time.Now().UnixMilli()+a.clock)}
	if cut<=0{return}
	cell,epoch:=a.cell,a.cell.marketSource
	work:=a.chanWorkContext()
	var feed market.Feed
	if market.IsListed(ctx.Symbol){feed=a.chanListedHigherFeed(ctx.Symbol,ctx.Adjustment)}else if wave.CalendarForSymbol(ctx.Symbol)=="24/7"&&ctx.Source==""{feed=a.barFeed(ctx.Symbol)}
	var rows [3]chanLinkedPeriod
	for i,period:=range chanLinkedPeriods{
		rows[i]=chanLinkedPeriod{Interval:period,Status:"unavailable"}
		if period==ctx.Interval{rows[i].Bars=slices.Clone(bars);rows[i].Status="ready";continue}
		if peer,ok:=a.existingBarsSnapshot(ctx.Symbol,period,cut);ok&&len(peer)>0{rows[i].Bars=peer;rows[i].Status="ready"}
	}
	s.linked.Busy=true
	a.spawn(func(){
		for i,r:=range rows{
			if work.Err()!=nil{break}
			if len(r.Bars)>0||feed==nil{continue}
			request,cancel:=context.WithTimeout(work,8*time.Second)
			b,err:=feed.Klines(market.WithDemandReason(request,market.DemandChan),ctx.Symbol,r.Interval,cut,800)
			cancel()
			if err!=nil{rows[i].Status="error";continue}
			rows[i].Bars=b
			if len(b)>0{rows[i].Status="ready"}
		}
		a.post(func(){a.on(cell,func(){
			if s.linked.Key!=key{return}
			s.linked.Busy=false
			_,_,current,trusted:=a.chanLinkedContext()
			if work.Err()!=nil||!trusted||current!=key||cell.marketSource!=epoch||epoch!=nil&&!epoch.endpointCurrent(){return}
			s.linked.Rows=rows
			s.linked.LoadedAt=cut
			s.linked.Cache=[3]chanLinkedCache{}
		})})
	})
}
