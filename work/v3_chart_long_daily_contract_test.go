package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"candle/market"
	"candle/market/v3feed"
)

func TestPinnedHubLongDailyChartContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_LONG_DAILY_OUT")
	if path==""{t.Skip("cross-repository long daily transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var f struct{Factor,SHA256,First,Second string}
	if e=json.Unmarshal(raw,&f);e!=nil{t.Fatal(e)}
	var p struct{Cursor string `json:"cursor"`;NextFrom *int64 `json:"next_from"`}
	if e=json.Unmarshal([]byte(f.First),&p);e!=nil||p.NextFrom==nil{t.Fatal(p,e)}
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		q:=r.URL.Query()
		if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"||q.Get("period")!="1d"{t.Error(r.URL)}
		switch calls.Add(1){
		case 1:
			if r.URL.Path!="/v3/factors"{t.Error(r.URL)}
			w.Header().Set("X-Factor-SHA256",f.SHA256);_,_=w.Write([]byte(f.Factor))
		case 2:
			if r.URL.Path!="/v3/snapshot"||q.Get("from")!="86400000"||q.Get("to")!="63158400000"||q.Has("cursor"){t.Error(r.URL)}
			_,_=w.Write([]byte(f.First))
		case 3:
			if r.URL.Path!="/v3/snapshot"||q.Get("cursor")!=p.Cursor||q.Get("to")!="63158400000"{t.Error(r.URL)}
			_,_=w.Write([]byte(f.Second))
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token",dailyHistoryDays:"731"}
	if s,e:=v.open(ctx,"US:AAPL","1d",0,1000);e==nil||s!=nil||calls.Load()!=0{t.Fatal(s,e,calls.Load())}
	v.dailyHistoryDays="730"
	s,e:=v.open(ctx,"US:AAPL","1d",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	bars,e:=s.bars(ctx,s.prior)
	if e!=nil||len(bars)!=300||bars[256].H!=110||bars[256].Finality!=market.FinalityUnknown||s.pin!=f.SHA256||calls.Load()!=3{t.Fatal(len(bars),e,calls.Load())}
	if s.prior.Interval!=(v3feed.Interval{Start:86400000,End:63158400000}){t.Fatal(s.prior.Interval)}
}
