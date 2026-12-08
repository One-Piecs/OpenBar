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

func TestV3CNStockSymbolMapping(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"SSE:600519","600519.SH"},{"SSE:688001","688001.SH"},
		{"SZSE:000001","000001.SZ"},{"SZSE:300750","300750.SZ"},
		{"SSE:000001",""},{"SZSE:399001",""},{"SSE:510300",""},
		{"SSE:60051",""},{"SZSE:ABCDEF",""},{"SSE:900901",""},
		{"HKEX:00700","700.HK"},{"US:AAPL","AAPL.US"},
	} {
		got, err := v3ChartSymbol(tc.in)
		if got!=tc.want || (err==nil)!=(tc.want!="") { t.Fatal(tc,got,err) }
	}
}

func TestPinnedHubCNStockChartContract(t *testing.T) {
	path:=os.Getenv("HUB_SYNTHETIC_CN_OUT")
	if path=="" { t.Skip("cross-repository stock transcript not supplied") }
	raw,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	var records map[string]struct {
		Factor string `json:"factor"`
		SHA256 string `json:"factor_sha256"`
		Snapshot string `json:"snapshot"`
		Revision string `json:"revision"`
	}
	if err=json.Unmarshal(raw,&records);err!=nil { t.Fatal(err) }
	for _,tc:=range []struct{ui,wire,other string}{
		{"SSE:600519","600519.SH","000001.SZ"},
		{"SZSE:000001","000001.SZ","600519.SH"},
	}{
		t.Run(tc.wire,func(t *testing.T){
			f,ok:=records[tc.wire]
			other,okOther:=records[tc.other]
			if !ok||!okOther||f.SHA256==other.SHA256{t.Fatal("missing separate factors")}
			var calls atomic.Int32
			var wrong atomic.Bool
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls.Add(1)
				if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"||r.URL.Query().Get("symbol")!=tc.wire{t.Error("wrong request",r.URL)}
				switch r.URL.Path{
				case "/v3/factors":
					rec:=f
					if wrong.Load(){rec=other}
					w.Header().Set("X-Factor-SHA256",rec.SHA256)
					_,_=w.Write([]byte(rec.Factor))
				case "/v3/snapshot":
					if r.URL.Query().Get("period")!="1m"||r.URL.Query().Get("session")!="regular"{t.Error(r.URL)}
					_,_=w.Write([]byte(f.Snapshot))
				case "/v3/revisions":
					_,_=w.Write([]byte(f.Revision))
				default:t.Error(r.URL);w.WriteHeader(500)
				}
			}))
			defer srv.Close()
			ctx:=context.Background()
			v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token"}
			wrong.Store(true)
			if s,e:=v.open(ctx,tc.ui,"1m",0,1000);e==nil||s!=nil||calls.Load()!=1{t.Fatal(s,e,calls.Load())}
			wrong.Store(false)
			s,e:=v.open(ctx,tc.ui,"1m",0,1000)
			if e!=nil{t.Fatal(e)}
			defer s.client.Close()
			if s.prior.Dataset.Symbol!=tc.wire||s.pin!=f.SHA256||calls.Load()!=3{t.Fatal(s.prior.Dataset,calls.Load())}
			a,e:=s.bars(ctx,s.prior)
			if e!=nil||len(a)!=60||a[0].H!=50.5||a[10].H!=75.5||a[0].Finality!=market.FinalityUnknown{t.Fatal(a,e)}
			b,changed,e:=s.poll(ctx)
			if e!=nil||!changed||len(b)!=60||b[10].H!=90||a[10].H!=75.5||calls.Load()!=4{t.Fatal(b,changed,e)}
			if _,e=v3feed.OpenStore(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("stock admitted to legacy research store")}
			if _,e=v3feed.OpenJournal(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("stock admitted to legacy research journal")}
		})
	}
}
