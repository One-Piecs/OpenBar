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

func TestPinnedHubFactorRolloverContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_ROLL_OUT")
	if path==""{t.Skip("cross-repository rollover transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var f struct{FirstFactor,FirstPin,FirstSnapshot,SecondFactor,SecondPin,SecondSnapshot,Revision string}
	if e=json.Unmarshal(raw,&f);e!=nil||f.FirstPin==""||f.FirstPin==f.SecondPin{t.Fatal("invalid transcript",e)}
	var second struct{EventCursor string `json:"event_cursor"`}
	if e=json.Unmarshal([]byte(f.SecondSnapshot),&second);e!=nil||second.EventCursor==""{t.Fatal(e)}
	var phase,factors,snapshots,revisions atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"||r.Header.Get("Authorization")!="Bearer synthetic-contract-token"{t.Error("unexpected mutation or credential")}
		q:=r.URL.Query()
		if q.Get("symbol")!="AAPL.US"{t.Error(r.URL)}
		switch r.URL.Path{
		case "/v3/factors":
			factors.Add(1)
			if phase.Load()==0{w.Header().Set("X-Factor-SHA256",f.FirstPin);_,_=w.Write([]byte(f.FirstFactor))}else{w.Header().Set("X-Factor-SHA256",f.SecondPin);_,_=w.Write([]byte(f.SecondFactor))}
		case "/v3/snapshot":
			snapshots.Add(1)
			if q.Get("from")!="60000"||q.Get("period")!="1m"||q.Get("session")!="regular"{t.Error(r.URL)}
			if phase.Load()==0{
				if q.Get("to")!="3660000"{t.Error(r.URL)}
				_,_=w.Write([]byte(f.FirstSnapshot))
			}else{
				if q.Get("to")!="3720000"{t.Error(r.URL)}
				if phase.Load()==1{w.WriteHeader(503);return}
				_,_=w.Write([]byte(f.SecondSnapshot))
			}
		case "/v3/revisions":
			revisions.Add(1)
			if q.Get("cursor")!=second.EventCursor{t.Error("did not resume at replacement cursor",r.URL)}
			_,_=w.Write([]byte(f.Revision))
		default:t.Error(r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-contract-token"}
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	before,e:=s.bars(ctx,s.prior)
	if e!=nil||len(before)!=60||before[10].H!=151||s.pin!=f.FirstPin{t.Fatal(e)}
	cursor:=s.prior.Cursor
	phase.Store(1)
	if b,changed,e:=s.rollFactor(ctx);e==nil||changed||b!=nil||s.pin!=f.FirstPin||s.prior.Cursor!=cursor{t.Fatal("failed rollover changed state",e)}
	phase.Store(2)
	after,changed,e:=s.rollFactor(ctx)
	if e!=nil||!changed||len(after)!=61||after[10].H!=90||after[0].H!=50.5||after[60].H!=101||before[10].H!=151||
		s.pin!=f.SecondPin||s.prior.Cursor!=second.EventCursor||s.prior.Interval!=(v3feed.Interval{Start:60000,End:3720000}){t.Fatal(e,changed,s.prior.Interval)}
	bars,changed,e:=s.poll(ctx)
	if e!=nil||!changed||len(bars)!=61||bars[60].H!=120||after[60].H!=101||s.pin!=f.SecondPin||s.prior.Cursor==second.EventCursor||revisions.Load()!=1{t.Fatal(e,changed)}
	if _,changed,e=s.rollFactor(ctx);e!=nil||changed||snapshots.Load()!=3||factors.Load()!=4{t.Fatal(e,changed,snapshots.Load(),factors.Load())}
}
