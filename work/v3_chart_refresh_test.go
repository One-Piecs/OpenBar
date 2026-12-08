package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/market/v3feed"
)

func TestV3NonemptyRefreshUsesEvidenceAndKeepsPin(t *testing.T){
	d,i,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:=func(n string)string{return "e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+"."+n}
	var factors,plans,snaps,posts atomic.Int32
	var pending atomic.Bool
	var fail atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch q.URL.Path{
		case "/v3/factors":
			factors.Add(1);w.Header().Set("X-Factor-SHA256",pin);_,_=w.Write(raw)
		case "/v3/snapshot":
			n:=snaps.Add(1)
			v:=append([]v3feed.Observation(nil),rows...)
			seq:="60"
			if n>1{seq="61";v[10].Bar.High="180";v[10].Revision="2";v[10].CommitID="61"}
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor(seq)[2:]+"."+seq,"event_cursor":cursor(seq),"bars":v})
		case "/v3/sync-plan":
			plans.Add(1)
			if fail.Load(){w.WriteHeader(503);return}
			p:=v3feed.SyncPlan{Dataset:d,Interval:i,AsOf:time.Now().UnixMilli(),MaxAgeSeconds:86400,Unverified:[]v3feed.Interval{i},RefreshPending:[]v3feed.Interval{}}
			if pending.Load(){p.RefreshPending=[]v3feed.Interval{i}}
			_=json.NewEncoder(w).Encode(p)
		case "/v3/capabilities":
			_=json.NewEncoder(w).Encode(v3feed.Capabilities{Protocol:3,Mode:"explicit_sync",Source:"longbridge",Basis:"date-v1",Snapshot:true,RevisionHTTP:true,RevisionWS:true,Factors:true,ExplicitSync:true,LocalQuota:true,SyncScopeGuard:true,ProviderStatus:"unknown",MinuteMaxDays:31,NativeMaxDays:730,SyncMaxDays:31})
		case "/v3/sync":
			posts.Add(1)
			var body struct{Age int64 `json:"max_age_seconds"`}
			if q.Method!="POST"||q.Header.Get("X-Hub-Expected-Scope")!=d.Scope||json.NewDecoder(q.Body).Decode(&body)!=nil||body.Age!=86400{t.Error("wrong refresh policy")}
			_=json.NewEncoder(w).Encode(v3feed.SyncResult{Dataset:d,Pages:1,Missing:[]v3feed.Interval{i}})
		default:t.Error(q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-token-123"}
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	g:=&autoSyncGate{}
	p:=autoSyncPolicy{true,d.Scope}
	if e=s.refreshCachePlan(ctx,p,g,false);e!=nil||plans.Load()!=0{t.Fatal(e)}
	if e=s.refreshCachePlan(ctx,p,g,true);e!=nil||plans.Load()!=1||posts.Load()!=0{t.Fatal(e)}
	fail.Store(true)
	if e=s.refreshCachePlan(ctx,p,g,true);e==nil||s.prior.Cursor!=cursor("60")||posts.Load()!=0{t.Fatal(e)}
	fail.Store(false);pending.Store(true)
	if e=s.refreshCachePlan(ctx,p,g,true);e!=nil{t.Fatal(e)}
	bars,e:=s.bars(ctx,s.prior)
	if e!=nil||len(bars)!=60||bars[10].H!=180||s.pin!=pin||s.prior.Cursor!=cursor("61")||factors.Load()!=1||snaps.Load()!=2||posts.Load()!=1{t.Fatal(e,s.prior.Cursor,posts.Load())}
}
