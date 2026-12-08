package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestPinnedHubExtendedSessionChartContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_SESSION_OUT")
	if path==""{t.Skip("cross-repository session transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var records map[string]struct{
		Factor string `json:"factor"`
		SHA256 string `json:"factor_sha256"`
		Snapshot string `json:"snapshot"`
		Revision string `json:"revision"`
	}
	if e=json.Unmarshal(raw,&records);e!=nil{t.Fatal(e)}
	f,ok:=records["all"];other,okOther:=records["regular"]
	if !ok||!okOther||f.SHA256==other.SHA256{t.Fatal("missing independent session factors")}
	var calls atomic.Int32
	var wrong atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"||r.URL.Query().Get("symbol")!="AAPL.US"||r.URL.Query().Get("session")!="all"{t.Error(r.URL)}
		switch r.URL.Path{
		case "/v3/factors":
			rec:=f
			if wrong.Load(){rec=other}
			w.Header().Set("X-Factor-SHA256",rec.SHA256);_,_=w.Write([]byte(rec.Factor))
		case "/v3/snapshot":_,_=w.Write([]byte(f.Snapshot))
		case "/v3/revisions":_,_=w.Write([]byte(f.Revision))
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token",extended:true}
	wrong.Store(true)
	if s,e:=v.open(ctx,"US:AAPL","1m",0,1000);e==nil||s!=nil||calls.Load()!=1{t.Fatal(s,e,calls.Load())}
	wrong.Store(false)
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	if s.prior.Dataset.Session!="all"||s.pin!=f.SHA256||calls.Load()!=3{t.Fatal(s.prior.Dataset,calls.Load())}
	a,e:=s.bars(ctx,s.prior)
	if e!=nil||len(a)!=60||a[10].H!=75.5{t.Fatal(a,e)}
	b,changed,e:=s.poll(ctx)
	if e!=nil||!changed||len(b)!=60||b[10].H!=90||calls.Load()!=4{t.Fatal(b,changed,e)}
	if _,e=v3feed.OpenStore(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("all-session admitted to regular research store")}
	if _,e=v3feed.OpenJournal(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("all-session admitted to regular research journal")}
}
