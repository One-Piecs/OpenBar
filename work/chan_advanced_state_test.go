package main

import (
	"context"
	"errors"
	"math"
	"testing"

	"candle/chanlun"
	"candle/market"
)

func advancedStateFixture(t *testing.T)(chanAdvancedScope,[]market.Bar,[]int64,chanlun.AdvancedConfig){
	t.Helper()
	scope:=chanAdvancedScope{Cell:&cell{},IndicatorID:9,Symbol:"SOXL",Interval:"1m",
		Scope:"hub-test",Source:"hub",Session:"RTH",Adjustment:"none",Provenance:"synthetic sealed fixture",Cutoff:300000}
	b:=[]market.Bar{{T:60000,O:10,H:11,L:9,C:10,V:1},{T:120000,O:11,H:12,L:10,C:11,V:2},{T:180000,O:12,H:13,L:11,C:12,V:3}}
	return scope,b,[]int64{120000,180000,240000},chanlun.DefaultAdvancedConfig()
}
func advancedStateRequest(t *testing.T,sc chanAdvancedScope,b []market.Bar,at []int64,c chanlun.AdvancedConfig)*chanAdvancedRequest{
	t.Helper();r,e:=newChanAdvancedRequest(sc,b,at,c);if e!=nil{t.Fatal(e)};return r
}
func advancedStateCompute(t *testing.T,j *chanAdvancedJob)chanlun.AdvancedResult{
	t.Helper();r,e:=chanlun.AnalyzeAdvanced(j.request.bars,j.request.at,j.request.config);if e!=nil{t.Fatal(e)};return r
}
func TestChanAdvancedStateFingerprint(t *testing.T){
	sc,b,at,c:=advancedStateFixture(t)
	r:=advancedStateRequest(t,sc,b,at,c)
	b[0].V++
	if r.bars[0].V!=1{t.Fatal("input alias")}
	q:=advancedStateRequest(t,sc,b,at,c)
	if r.key==q.key||r.key.Fingerprint==q.key.Fingerprint{t.Fatal("historical volume correction invisible")}
	at[0]++
	if r.at[0]!=120000{t.Fatal("availability alias")}
	z:=advancedStateRequest(t,sc,b,at,c)
	if z.key.Fingerprint==q.key.Fingerprint{t.Fatal("availability correction invisible")}
	for _,change:=range []func(*chanAdvancedScope){
		func(s *chanAdvancedScope){s.Generation++},func(s *chanAdvancedScope){s.ReplayGeneration++},
		func(s *chanAdvancedScope){s.Replay=true},func(s *chanAdvancedScope){s.Epoch=&marketSourceEpoch{}},
		func(s *chanAdvancedScope){s.Cutoff++},func(s *chanAdvancedScope){s.Offset++},
		func(s *chanAdvancedScope){s.Source="other"},func(s *chanAdvancedScope){s.Session="ETH"},
		func(s *chanAdvancedScope){s.Adjustment="other"},func(s *chanAdvancedScope){s.Symbol="SOXS"},
		func(s *chanAdvancedScope){s.Interval="5m"},func(s *chanAdvancedScope){s.IndicatorID++},
		func(s *chanAdvancedScope){s.Cell=&cell{}},func(s *chanAdvancedScope){s.Provenance="other"},
	}{
		x:=sc;change(&x);if advancedStateRequest(t,x,b,at,c).key==z.key{t.Fatal("scope identity alias")}
	}
	c.Momentum=chanlun.MomentumPeak
	if advancedStateRequest(t,sc,b,at,c).key==z.key{t.Fatal("config identity alias")}
	b[0].V=math.NaN()
	if _,e:=newChanAdvancedRequest(sc,b,at,c);e==nil{t.Fatal("accepted NaN")}
	b[0].V=1;at[2]=sc.Cutoff+1
	if _,e:=newChanAdvancedRequest(sc,b,at,c);e==nil{t.Fatal("accepted future bar")}
}
func TestChanAdvancedStateCoalescing(t *testing.T){
	sc,b,at,c:=advancedStateFixture(t)
	s:=&chanAdvancedState{}
	r:=advancedStateRequest(t,sc,b,at,c)
	a:=s.offer(context.Background(),r)
	if a==nil||s.status!="loading"||s.offer(context.Background(),r)!=nil{t.Fatal("initial slot/cache")}
	for i:=0;i<30;i++{
		sc.ReplayGeneration++;sc.Replay=true
		r=advancedStateRequest(t,sc,b,at,c)
		if s.offer(context.Background(),r)!=nil||s.active!=a{t.Fatal("concurrent work")}
	}
	if a.ctx.Err()==nil||s.pending==nil||s.pending.request!=r{t.Fatal("latest pending not retained")}
	next:=s.finish(a,advancedStateCompute(t,a),nil,true)
	if next==nil||next.request!=r||s.active!=next||s.result!=nil{t.Fatal("stale completion accepted or pending lost")}
	if s.finish(a,chanlun.AdvancedResult{},nil,true)!=nil||s.active!=next{t.Fatal("duplicate completion cleared new busy")}
	s.finish(next,advancedStateCompute(t,next),nil,true)
	if s.status!="ready"||s.active!=nil||s.pending!=nil{t.Fatal("latest request not ready")}
	if _,_,ok:=s.visible(r.key);!ok{t.Fatal("current result hidden")}
	if _,_,ok:=s.visible(a.request.key);ok{t.Fatal("old result displayed")}
	if s.offer(context.Background(),r)!=nil{t.Fatal("cache hit recalculated")}
	s.invalidate("Legacy")
	if _,_,ok:=s.visible(r.key);ok||s.result!=nil{t.Fatal("Legacy switch retained Advanced display")}
}
func TestChanAdvancedStateCancellationRetry(t *testing.T){
	sc,b,at,c:=advancedStateFixture(t)
	r:=advancedStateRequest(t,sc,b,at,c)
	s:=&chanAdvancedState{}
	p,cancel:=context.WithCancel(context.Background())
	j:=s.offer(p,r);cancel()
	s.finish(j,advancedStateCompute(t,j),nil,true)
	if s.result!=nil||s.active!=nil||s.hasDesired{t.Fatal("cancelled result accepted")}
	j=s.offer(context.Background(),r)
	s.finish(j,chanlun.AdvancedResult{},errors.New("synthetic failure"),true)
	if s.status!="error"||s.result!=nil{t.Fatal("partial failure published")}
	j=s.offer(context.Background(),r)
	wrong:=advancedStateCompute(t,j);wrong.InputFingerprint="wrong"
	s.finish(j,wrong,nil,true)
	if s.status!="error"{t.Fatal("wrong fingerprint accepted")}
	sc.Offset=3;sc.DegradedReason="gap";r=advancedStateRequest(t,sc,b,at,c)
	j=s.offer(context.Background(),r);s.finish(j,advancedStateCompute(t,j),nil,true)
	if _,offset,ok:=s.visible(r.key);!ok||offset!=3||s.status!="degraded"{t.Fatal("degraded offset lost")}
	j=s.offer(context.Background(),advancedStateRequest(t,func()chanAdvancedScope{x:=sc;x.Generation++;return x}(),b,at,c))
	s.invalidate("deleted")
	if j.ctx.Err()==nil||s.active!=j{t.Fatal("cancel must keep active slot until exit")}
	s.finish(j,advancedStateCompute(t,j),nil,false)
	if s.active!=nil||s.result!=nil||s.pending!=nil{t.Fatal("deleted state retained work")}
}
func TestChanAdvancedStateParams(t *testing.T){
	p:=make([]float64,chanParamCount);p[chanParamDivergenceThreshold]=chanlun.DefaultDivergenceThreshold
	if _,ok:=chanAdvancedConfigForParams(p);ok{t.Fatal("default Legacy unexpectedly enabled")}
	p[chanParamEngine]=1
	a,ok:=chanAdvancedConfigForParams(p);if !ok{t.Fatal("valid opt-in rejected")}
	p[chanParamShowBSP]=1;p[chanParamShowCandidate]=1
	b,ok:=chanAdvancedConfigForParams(p);if !ok||a!=b{t.Fatal("display flags changed algorithm")}
	p[chanParamMomentum]=99
	if _,ok:=chanAdvancedConfigForParams(p);ok{t.Fatal("invalid opt-in accepted")}
}
