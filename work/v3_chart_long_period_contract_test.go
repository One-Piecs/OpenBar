package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"candle/market"
	"candle/market/v3feed"
)

func TestPinnedHubLongPeriodChartContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_LONG_PERIOD_OUT")
	if path==""{t.Skip("cross-repository long-period transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var records map[string]struct{Factor,SHA256,Snapshot,Revision string}
	if e=json.Unmarshal(raw,&records);e!=nil{t.Fatal(e)}
	for _,iv:=range []string{"1w","1M"}{
		t.Run(iv,func(t *testing.T){
			f,ok:=records[iv];if !ok{t.Fatal("missing period")}
			var calls atomic.Int32
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls.Add(1)
				if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"||r.URL.Query().Get("period")!=iv{t.Error(r.URL)}
				switch r.URL.Path{
				case "/v3/factors":w.Header().Set("X-Factor-SHA256",f.SHA256);_,_=w.Write([]byte(f.Factor))
				case "/v3/snapshot":_,_=w.Write([]byte(f.Snapshot))
				case "/v3/revisions":_,_=w.Write([]byte(f.Revision))
				default:t.Error(r.URL);w.WriteHeader(500)
				}
			}))
			defer srv.Close()
			ctx:=context.Background()
			v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token"}
			s,e:=v.open(ctx,"US:AAPL",iv,0,1000)
			if e!=nil{t.Fatal(e)}
			defer s.client.Close()
			if s.prior.Dataset.Period!=iv||s.pin!=f.SHA256||calls.Load()!=2{t.Fatal(s.prior.Dataset,calls.Load())}
			bars,e:=s.bars(ctx,s.prior)
			if e!=nil||len(bars)!=3||bars[0].H!=55||bars[1].H!=110||bars[0].Finality!=market.FinalityUnknown{t.Fatal(bars,e)}
			// A valid raw revision is not necessarily a valid projection.
			before:=s.prior.Cursor
			revised,changed,e:=s.poll(ctx)
			if !errors.Is(e,v3feed.ErrFactors)||changed||revised!=nil||s.prior.Cursor!=before||calls.Load()!=3{t.Fatal(revised,changed,e)}
			// Explicitly remove a closing boundary; fail closed even with
			// a correctly pinned factor record.
			p:=s.prior
			p.Bars=append([]v3feed.Observation(nil),p.Bars...)
			p.Bars[0].Bar.CloseAt=nil
			if _,e=s.bars(ctx,p);!errors.Is(e,v3feed.ErrFactors){t.Fatal(e)}
			if _,e=v3feed.OpenStore(t.TempDir(),s.prior.Dataset,s.prior.Interval,100);e==nil{t.Fatal("long period admitted to research store")}
		})
	}
}
