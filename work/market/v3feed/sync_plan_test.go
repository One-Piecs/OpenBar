package v3feed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSyncPlanValidation(t *testing.T){
	d:=Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"test-scope",Basis:"date-v1"}
	i:=Interval{Start:10,End:50}
	var mode atomic.Int32
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="GET"||r.URL.Path!="/v3/sync-plan"||r.URL.Query().Get("max_age_seconds")!="86400"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("bad request")}
		p:=SyncPlan{Dataset:d,Interval:i,AsOf:time.Now().UnixMilli(),MaxAgeSeconds:86400,Unverified:[]Interval{{20,50}},RefreshPending:[]Interval{{30,50}}}
		switch mode.Load(){
		case 1:p.Dataset.Scope="other"
		case 2:p.RefreshPending=[]Interval{{10,50}}
		case 3:p.AsOf-=60000
		case 4:p.Complete=true
		case 5:p.RefreshPending=[]Interval{}
		case 6:p.RefreshPending=nil
		}
		_=json.NewEncoder(w).Encode(p)
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)}
	defer c.Close()
	for k:=int32(0);k<=6;k++{
		mode.Store(k)
		v,e:=c.PlanSync(context.Background(),d,i,86400)
		if (e==nil)!=(k==0||k==5){t.Fatal(k,v,e)}
		if k==5&&len(v.RefreshPending)!=0{t.Fatal(v)}
	}
	if _,e=c.PlanSync(context.Background(),d,i,86401);e==nil||calls.Load()!=7{t.Fatal(e,calls.Load())}
}
