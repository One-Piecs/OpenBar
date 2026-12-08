package v3feed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestPinnedHubSyncWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_SYNC_OUT");if path==""{t.Skip("cross-repository sync transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var f struct{Capabilities,Partial,Rate,RetryAfter string}
	if e=json.Unmarshal(raw,&f);e!=nil{t.Fatal(e)}
	var posts atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Authorization")!="Bearer synthetic-test-token"{t.Error("bad auth")}
		switch r.URL.Path{
		case "/v3/capabilities":
			if r.Method!="GET"{t.Error("bad method")}
			_,_=fmt.Fprint(w,f.Capabilities)
		case "/v3/sync":
			var q syncRequest
			if r.Method!="POST"||r.Header.Get("X-Hub-Expected-Scope")!="owner-scope"||json.NewDecoder(r.Body).Decode(&q)!=nil||
				q!=(syncRequest{"AAPL.US","1m","regular","none",60000,180000,300,"interactive"}){t.Error("incorrect request",q)}
			if posts.Add(1)==1{_,_=fmt.Fprint(w,f.Partial)}else{w.Header().Set("Retry-After",f.RetryAfter);w.WriteHeader(429);_,_=fmt.Fprint(w,f.Rate)}
		default:t.Error("unexpected endpoint",r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-test-token",1);if e!=nil{t.Fatal(e)};defer c.Close()
	d:=Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"owner-scope",Basis:"date-v1"}
	i:=Interval{Start:60000,End:180000}
	v,e:=c.Sync(context.Background(),d,i,300,"interactive")
	if e==nil||v.Error!="page_budget_exhausted"||v.Complete||v.Pages!=1||len(v.Missing)!=1||v.Missing[0]!=i||posts.Load()!=1{t.Fatal(v,e)}
	v,e=c.Sync(context.Background(),d,i,300,"interactive")
	if e==nil||v.Error!="rate_limited"||v.Complete||v.Pages!=1||v.RetryAfterSeconds!=2||posts.Load()!=2{t.Fatal(v,e)}
}
