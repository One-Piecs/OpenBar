package main

import(
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market"
)

func TestDefaultV3ChartRouting(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2=false,false
	for _,sym:=range []string{"US:AAPL","HKEX:00700","SSE:600519"}{
		if _,ok:=a.barFeed(sym).(v3ChartFeed);!ok{t.Fatal("not V3",sym)}
		if _,ok:=a.feedOf(sym).(v3ChartFeed);!ok{t.Fatal("quote routed to legacy",sym)}
	}
	if _,ok:=a.barFeed("BTCUSDT").(v3ChartFeed);ok{t.Fatal("crypto rerouted")}
	a.set.HubV2=true
	if _,ok:=a.barFeed("US:AAPL").(market.Longbridge);!ok{t.Fatal("explicit V2 unavailable")}
	a.set.HubOff=true
	if _,ok:=a.barFeed("US:AAPL").(market.Yahoo);!ok{t.Fatal("explicit Hub disable unavailable")}
	if machineOwn(settings{HubV2:true},settings{}).HubV2{t.Fatal("bundle imported V2 selection")}
}

func TestV3OrdinaryChartSnapshotOnly(t *testing.T){
	d,_,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	var calls atomic.Int32
	var bad atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		if q.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("missing auth")}
		switch q.URL.Path{
		case "/v3/factors":
			w.Header().Set("X-Factor-SHA256",pin)
			if bad.Load(){w.WriteHeader(404);return}
			_,_=w.Write(raw)
		case "/v3/snapshot":
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
		default:t.Error("unexpected endpoint",q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	v:=v3ChartFeed{base:srv.URL,token:"synthetic-token-123"}
	ctx:=context.Background()
	for _,tc:=range []struct{sym,iv string;end int64}{{"US:AAPL","1h",0},{"US:AAPL","1m",1},{"SSE:600519","1m",0}}{
		if bars,e:=v.Klines(ctx,tc.sym,tc.iv,tc.end,1000);e==nil||bars!=nil{t.Fatal("unsupported accepted",tc,e)}
	}
	if calls.Load()!=0{t.Fatal("unsupported request used network")}
	bars,e:=v.Klines(ctx,"US:AAPL","1m",0,1000)
	if e!=nil||len(bars)!=60||bars[10].H!=151||bars[10].Finality!=market.FinalityUnknown||calls.Load()!=2{t.Fatal(bars,e,calls.Load())}
	bad.Store(true)
	if bars,e=v.Klines(ctx,"US:AAPL","1m",0,1000);e==nil||bars!=nil||calls.Load()!=3{t.Fatal("missing factor fallback",e)}
}
