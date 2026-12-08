package main

import(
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

func TestV3EmptyCacheAutoSyncPinnedReload(t *testing.T){
	d,_,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:=func(n string)string{return "e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+"."+n}
	var factors,snaps,posts,caps atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch q.URL.Path{
		case "/v3/factors":
			factors.Add(1);w.Header().Set("X-Factor-SHA256",pin);_,_=w.Write(raw)
		case "/v3/snapshot":
			n:=snaps.Add(1)
			if n==1{
				_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor("0")[2:]+".0","event_cursor":cursor("0"),"bars":[]v3feed.Observation{}})
			}else{
				_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor("60")[2:]+".60","event_cursor":cursor("60"),"bars":rows})
			}
		case "/v3/capabilities":
			caps.Add(1)
			_=json.NewEncoder(w).Encode(v3feed.Capabilities{Protocol:3,Mode:"explicit_sync",Source:"longbridge",Basis:"date-v1",Snapshot:true,RevisionHTTP:true,RevisionWS:true,Factors:true,ExplicitSync:true,LocalQuota:true,SyncScopeGuard:true,ProviderStatus:"unknown",MinuteMaxDays:31,NativeMaxDays:730,SyncMaxDays:31})
		case "/v3/sync":
			posts.Add(1)
			if q.Method!="POST"||q.Header.Get("X-Hub-Expected-Scope")!=d.Scope{t.Error("incorrect mutation")}
			_=json.NewEncoder(w).Encode(v3feed.SyncResult{Dataset:d,Pages:1,Error:"page_budget_exhausted",Missing:[]v3feed.Interval{r.Factors.Interval}})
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
	if e=s.fillEmptyCache(ctx,autoSyncPolicy{},g);e!=nil||posts.Load()!=0{t.Fatal(e)}
	if e=s.fillEmptyCache(ctx,autoSyncPolicy{true,"wrong"},g);e==nil||posts.Load()!=0{t.Fatal(e)}
	if e=s.fillEmptyCache(ctx,autoSyncPolicy{true,d.Scope},g);e!=nil{t.Fatal(e)}
	bars,e:=s.bars(ctx,s.prior)
	if e!=nil||len(bars)!=60||s.pin!=pin||factors.Load()!=1||snaps.Load()!=2||posts.Load()!=1||caps.Load()!=1{t.Fatal(e,len(bars),factors.Load(),snaps.Load(),posts.Load(),caps.Load())}
	if e=s.fillEmptyCache(ctx,autoSyncPolicy{true,d.Scope},g);e!=nil||posts.Load()!=1{t.Fatal(e)}
}

func TestV3AutoSyncGateBounds(t *testing.T){
	g:=&autoSyncGate{}
	ctx:=context.Background()
	now:=time.Now()
	key:=autoSyncKey{interval:v3feed.Interval{Start:1,End:2}}
	var calls int
	fn:=func()error{calls++;return nil}
	if e:=g.run(ctx,key,now,fn);e!=nil{t.Fatal(e)}
	if e:=g.run(ctx,key,now.Add(time.Hour),fn);e==nil{t.Fatal("duplicate admitted")}
	key.interval.End++
	if e:=g.run(ctx,key,now,fn);e==nil{t.Fatal("interval budget bypass")}
	for k:=1;k<autoSyncMaxAttempts;k++{
		key.interval.End++
		if e:=g.run(ctx,key,now.Add(time.Duration(k)*time.Minute),fn);e!=nil{t.Fatal(e)}
	}
	key.interval.End++
	if e:=g.run(ctx,key,now.Add(time.Hour),fn);e==nil||calls!=autoSyncMaxAttempts{t.Fatal(e,calls)}
}
