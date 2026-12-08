package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3SyncExplicitAuthorizationAndBudget(t *testing.T){
	var gets,posts atomic.Int32
	var guarded atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/v3/capabilities":
			gets.Add(1)
			_=json.NewEncoder(w).Encode(v3feed.Capabilities{Protocol:3,Mode:"explicit_sync",Source:"longbridge",Basis:"date-v1",Snapshot:true,RevisionHTTP:true,RevisionWS:true,ExplicitSync:true,LocalQuota:true,SyncScopeGuard:guarded.Load(),ProviderStatus:"unknown",MinuteMaxDays:31,NativeMaxDays:730,SyncMaxDays:31})
		case "/v3/sync":
			posts.Add(1)
			if r.Method!="POST"||r.Header.Get("X-Hub-Expected-Scope")!="test-scope"{t.Error("wrong scope")}
			_=json.NewEncoder(w).Encode(v3feed.SyncResult{Dataset:v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"test-scope",Basis:"date-v1"},Pages:1,Complete:false,Missing:[]v3feed.Interval{{Start:60000,End:180000}}})
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	base:=[]string{"-hub",srv.URL,"-symbol","US:AAPL","-scope","test-scope","-from-ms","60000","-to-ms","180000"}
	var out bytes.Buffer
	run:=func(args []string)error{out.Reset();return runV3Sync(context.Background(),args,"synthetic-token-123",&out,&out)}
	if e:=run(base);e==nil||gets.Load()!=0||posts.Load()!=0{t.Fatal(e)}
	args:=append(append([]string{},base...),"-allow-sync")
	if e:=run(args);e==nil||gets.Load()!=1||posts.Load()!=0{t.Fatal(e)}
	guarded.Store(true)
	if e:=run(args);e==nil||gets.Load()!=2||posts.Load()!=1{t.Fatal(e)}
	var v v3feed.SyncResult
	if e:=json.Unmarshal(out.Bytes(),&v);e!=nil||v.Complete||v.Pages!=1{t.Fatal(out.String(),e)}
	if e:=run(append(args,"-period","1w"));e==nil||gets.Load()!=2||posts.Load()!=1{t.Fatal(e)}
}
