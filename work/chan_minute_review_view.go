package main

import (
	"fmt"

	"candle/lang"
	"github.com/egoist/mygo/ui"
)

type chanJournalMinuteResult struct{
	Key string
	Targets [2]chanMinuteEvidence
}

func(a *application)watchChanJournalMinute(c *ui.Context,t *ui.Theme,k palette,s *series,r chanForecastSnapshot){
	parent,ok:=chanJournalAmbiguous(r)
	if !ok||a.replay.active{return}
	scope,source,basis:=a.chanMarketIdentity()
	ctx:=r.Forecast.Context
	if r.Scope!=scope||ctx.Source!=source||ctx.Adjustment!=basis||ctx.Symbol!=a.symbol||ctx.Interval!=a.interval{return}
	key:=fmt.Sprintf("%s|%d|%d",r.Side,r.Created,r.Ended)
	if s.minuteReview.Key==key{
		for i,v:=range s.minuteReview.Targets{
			ui.Text(c,fmt.Sprintf("T%d · %s",i+1,lang.T(v.Status+" / "+v.Reason))).FontSize(10.5).TextColor(t.TextMuted)
			if v.Status=="minute"{ui.Text(c,chanValidationTimestamp(v.At)).FontSize(10.5).TextColor(t.TextMuted)}
		}
	}
	if s.minuteReviewBusy{return}
	if !ui.Button(c.Key("chan-minute-"+key),lang.T("核对同源1分钟K线")).Clicked(){return}
	feed:=a.chanMinuteFeed(ctx)
	session:=analysisSessionTag(a,a.symbol)
	cell,gen:=a.cell,a.gen
	epoch,replayGen:=cell.marketSource,a.analysisReplayGen
	work:=a.chanWorkContext()
	s.minuteReviewBusy=true
	a.spawn(func(){
		l:=chanMinuteLoader{ctx:work,feed:feed,context:ctx,session:session,remaining:1}
		p:=r.selectedSide()
		result:=chanJournalMinuteResult{Key:key}
		for i:=range result.Targets{result.Targets[i]=l.review(parent,r.Side=="long",p.InvalidationPrice,p.Targets[i].Price)}
		a.post(func(){a.on(cell,func(){
			s.minuteReviewBusy=false
			current,_,_:=a.chanMarketIdentity()
			if work.Err()!=nil||cell.gen!=gen||cell.analysisReplayGen!=replayGen||cell.marketSource!=epoch||current!=scope||a.replay.active||analysisSessionTag(a,a.symbol)!=session{return}
			s.minuteReview=result
		})})
	})
}
