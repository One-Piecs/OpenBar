package v3feed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)
func TestMinuteIntegrityReadOnlyAndScope(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	mode:=0
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		if r.Method!="GET"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("wrong request")}
		switch r.URL.Path{
		case "/v3/candle-quality":
			v:=map[string]any{"mode":"process_local_repository_diagnostic","coverage_certified":false,"candle_stale_update_rejected":1,"candle_finality_downgrade_rejected":2,"candle_ohlcv_regression_detected":3,"candle_revision_committed":4,"candle_confirmed_revision_committed":1}
			if mode==2{delete(v,"candle_stale_update_rejected")}
			_=json.NewEncoder(w).Encode(v)
		case "/v3/repairs":
			if r.URL.Query().Get("symbol")!=d.Symbol||r.URL.Query().Get("limit")!="100"{t.Error(r.URL)}
			task:=repairTask{ID:1,Dataset:d,Interval:Interval{60000,120000},Reason:"explicit_gap",Generation:1,RaisedAt:180000,Status:"pending"}
			if mode==1{task.Dataset.Scope="foreign"}
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"tasks":[]repairTask{task}})
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)};defer c.Close()
	v,e:=c.MinuteIntegrity(context.Background(),d)
	if e!=nil||v.CoverageCertified||v.OHLCVRegression!=3||v.RepairTasks!=1||v.UnresolvedTasks!=1||calls!=2{t.Fatal(v,e,calls)}
	for _,m:=range []int{1,2}{mode=m;if v,e=c.MinuteIntegrity(context.Background(),d);e==nil||v!=(MinuteIntegrity{}){t.Fatal(v,e)}}
}
