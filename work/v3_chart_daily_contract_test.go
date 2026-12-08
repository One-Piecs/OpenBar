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

func TestPinnedHubDailyChartContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_DAILY_OUT")
	if path==""{t.Skip("cross-repository daily transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var f struct{Factor string `json:"factor"`;SHA256 string `json:"factor_sha256"`;Snapshot string `json:"snapshot"`;Revision string `json:"revision"`;Basis string `json:"basis"`}
	if e=json.Unmarshal(raw,&f);e!=nil{t.Fatal(e)}
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"{t.Error("missing auth")}
		q:=r.URL.Query()
		switch r.URL.Path{
		case "/v3/factors":
			if q.Get("symbol")!="AAPL.US"{t.Error(r.URL)}
			w.Header().Set("X-Factor-SHA256",f.SHA256)
			_,_=w.Write([]byte(f.Factor))
		case "/v3/snapshot":
			if q.Get("period")!="1d"||q.Get("from")!="86400000"||q.Get("to")!="345600000"{t.Error(r.URL)}
			_,_=w.Write([]byte(f.Snapshot))
		case "/v3/revisions":
			if q.Get("period")!="1d"{t.Error(r.URL)}
			_,_=w.Write([]byte(f.Revision))
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token"}
	// The minute request deliberately receives a daily record and must
	// reject it before snapshot I/O.
	if s,e:=v.open(ctx,"US:AAPL","1m",0,1000);e==nil||s!=nil||calls.Load()!=1{t.Fatal(s,e,calls.Load())}
	s,e:=v.open(ctx,"US:AAPL","1d",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	if s.prior.Dataset.Period!="1d"||s.pin!=f.SHA256||calls.Load()!=3{t.Fatal(s.prior.Dataset,calls.Load())}
	a,e:=s.bars(ctx,s.prior)
	if e!=nil||len(a)!=3||a[0].H!=50.5||a[0].Finality!=market.FinalityUnknown||a[1].H!=106{t.Fatal(a,e)}
	b,changed,e:=s.poll(ctx)
	if e!=nil||!changed||len(b)!=3||b[0].H!=90||a[0].H!=50.5||calls.Load()!=4{t.Fatal(b,changed,e)}
	if _,e=v3feed.OpenStore(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("daily admitted to minute research store")}
	if _,e=v3feed.OpenJournal(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("daily admitted to minute research journal")}
}
