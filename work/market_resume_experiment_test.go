package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
)

func TestMarketResumeWindowPairedEvents(t *testing.T) {
	var w marketResumeWindow
	if event:=w.gain(resumeFocus);w.current(event){t.Fatal("unpaired startup gain accepted")}
	w.loss(resumeFocus)
	w.loss(resumeRestore)
	first:=w.gain(resumeFocus)
	if !w.current(first){t.Fatal("paired focus not identified")}
	second:=w.gain(resumeRestore)
	if !w.current(second)||w.current(first)||first.episode!=second.episode||first.sequence>=second.sequence{t.Fatal("same observed episode not identified")}
	w.loss(resumeFocus)
	third:=w.gain(resumeFocus)
	if !w.current(third)||third.episode==second.episode{t.Fatal("later loss reused previous episode")}
	if event:=w.gain(resumeShow);w.current(event)||w.current(third){t.Fatal("unpaired event failed open")}
}

// Exercise the real HTTP adapter, real reconciler and actual model closure.
// The positive case must suppress a later paired resume after application,
// not before; independently required work is never acknowledged by the proof.
func TestMarketResumeExperimentFullPage(t *testing.T) {
	for _,name:=range []string{"paired","observe","expired","unapplied","short-page","new-integrity","new-push","hard-repair","new-episode","watch-replaced","source-replaced","pending-candle","ordinary-event"}{
		t.Run(name,func(t *testing.T){
			a:=testApp()
			a.set.HubOff=false
			a.open("US:AAPL","1m")
			a.set.Chart.Type="candle"
			f:=a.share
			f.recoverMarket=make(chan struct{},1)
			f.previewRecovery=make(chan struct{},1)
			e:=f.beginMarketSourceAt(market.ChartHub,&market.ChartEndpointScope{})
			a.cell.marketSource=e
			a.feedPage=nil
			a.loading=false
			a.replay=replayState{}
			n:=1000
			if name=="short-page"{n=999}
			base:=time.Date(2026,12,9,15,0,0,0,time.UTC).Unix()
			rows:=make([]market.Bar,n)
			payload:=make([]map[string]any,n)
			for i:=range rows{
				at:=base+int64(i)*60
				rows[i]=market.Bar{T:at*1000,O:100,H:110,L:90,C:101,V:20,Session:"Intraday"}
				payload[i]=map[string]any{"time":at,"open":100,"high":110,"low":90,"close":101,"volume":20,"session":"Intraday"}
			}
			a.bars=slices.Clone(rows[:2])
			var calls atomic.Int64
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path!="/v1/kline"||r.URL.Query().Get("fresh")!="1"||r.URL.Query().Get("count")!="1000"{
					t.Errorf("unexpected request %s %s",r.URL.Path,r.URL.RawQuery)
					http.NotFound(w,r);return
				}
				calls.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{"fresh":true,"source":"upstream","candles":payload})
			}))
			defer srv.Close()
			lb:=market.Longbridge{Base:srv.URL,HTTP:srv.Client(),Session:"all"}
			ui:=make(chan func(),8)
			a.postModel=func(fn func()){ui<-fn}
			var window marketResumeWindow
			window.loss(resumeFocus)
			window.loss(resumeRestore)
			first:=window.gain(resumeFocus)
			if name=="expired"{first.at=first.at.Add(-marketResumeMaxAge-time.Second)}
			if name=="observe"{first.observeOnly=true}
			if !a.queueMarketResume(f,first){t.Fatal("first resume skipped")}
			ctx,cancel:=context.WithCancel(t.Context())
			done:=make(chan struct{})
			go func(){defer close(done);a.reconcileMarketBars(ctx,f,lb,"US:AAPL","1m")}()
			stop:=func(){
				cancel()
				select{case <-done:case <-time.After(5*time.Second):t.Error("worker did not stop")}
			}
			defer stop()
			var apply func()
			select{case apply=<-ui:case <-time.After(5*time.Second):t.Fatal("full response not delivered")}
			// Stop the worker only after testing the real queue admission.
			// Before apply, the intent cannot have a proof.
			if e.resume.proof.ticket.event.episode!=0{t.Fatal("proof before application")}
			if name!="unapplied"{apply()}
			if name!="unapplied"&&!slices.Equal(a.bars,rows){t.Fatal("canonical OHLCV differs from vendor page")}
			second:=window.gain(resumeRestore)
			switch name{
			case "observe":second.observeOnly=true
			case "new-integrity":e.integrity.note(market.CandleIntegrityNotice{Times:[]int64{rows[0].T}})
			case "new-push":e.watermark.mark(rows[0].T)
			case "hard-repair":f.noteDemandRecovery(market.DemandRepair)
			case "new-episode":window.loss(resumeFocus);second=window.gain(resumeFocus)
			case "watch-replaced":a.marketSync.advanceWatch()
			case "source-replaced":
				f.beginMarketSource(market.ChartFallback)
				a.cell.marketSource=f.beginMarketSource(market.ChartHub)
			case "pending-candle":
				e.candles.observe(market.CandlePricePreview{T:rows[n-1].T+60_000,Session:"Intraday",HasTradeActivity:true},time.Now().UnixMilli())
			case "ordinary-event":second=marketResumeEvent{}
			}
			admitted:=a.queueMarketResume(f,second)
			if admitted!=(name!="paired"){t.Fatalf("resume admission %v for %s",admitted,name)}
			if name=="paired"{
				if len(f.recoverMarket)!=0||calls.Load()!=1{t.Fatal("duplicate full pull not suppressed")}
				// Independent repair still enters the original mailbox.
				f.noteDemandRecovery(market.DemandRepair)
			}
			// With the exception of the positive case, every second intent
			// is admitted; even in the positive case an independent repair
			// must cause another actual vendor request.
			select{
			case <-ui:
			case <-time.After(5*time.Second):t.Fatal("admitted repair did not reach actual HTTP adapter")
			}
			if calls.Load()<2{t.Fatal("required second request disappeared")}
		})
	}
}


func TestMarketResumeDisabledDoesNotActivateProof(t *testing.T){
	a:=testApp()
	f:=newResumeGateSharedFeed()
	e:=f.beginMarketSource(market.ChartHub)
	if !a.queueMarketResume(f,marketResumeEvent{}){t.Fatal("legacy request suppressed")}
	if e.resume.active.Load()||e.resume.version.Load()!=0||e.resume.intent.Load()!=nil{t.Fatal("disabled path activated proof")}
	lb,stop:=startResumeGateWorker(t,f)
	nextResumeGateCall(t,lb,"latest",1000,0)
	stop()
	if e.resume.version.Load()!=0||e.resume.intent.Load()!=nil{t.Fatal("disabled worker updated proof")}
}
func TestMarketResumeAgeRejectsOutOfOrderAndDelayedEvents(t *testing.T){
	t0:=time.Now()
	for _,tc:=range []struct{first,second,now time.Time;want bool}{
		{t0,t0.Add(4*time.Second),t0.Add(4*time.Second),true},
		{t0,t0.Add(4*time.Second),t0.Add(11*time.Second),false},
		{t0,t0.Add(-time.Second),t0,false},
		{t0,t0.Add(time.Second),t0,false},
		{time.Time{},t0,t0,false},
	}{
		if marketResumeWithinAge(tc.first,tc.second,tc.now)!=tc.want{t.Fatal("unexpected age decision",tc)}
	}
}
