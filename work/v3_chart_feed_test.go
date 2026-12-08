package main

import(
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"strconv"
	"sync/atomic"
	"time"
	"testing"

	"candle/market"
	"candle/market/v3feed"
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
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-token-123"}
	ctx:=context.Background()
	for _,tc:=range []struct{sym,iv string;end int64}{{"US:AAPL","2w",0},{"US:AAPL","1m",1},{"SSE:000001","1m",0}}{
		if bars,e:=v.Klines(ctx,tc.sym,tc.iv,tc.end,1000);e==nil||bars!=nil{t.Fatal("unsupported accepted",tc,e)}
	}
	if calls.Load()!=0{t.Fatal("unsupported request used network")}
	bars,e:=v.Klines(ctx,"US:AAPL","1m",0,1000)
	if e!=nil||len(bars)!=60||bars[10].H!=151||bars[10].Finality!=market.FinalityUnknown||calls.Load()!=2{t.Fatal(bars,e,calls.Load())}
	bad.Store(true)
	if bars,e=v.Klines(ctx,"US:AAPL","1m",0,1000);e==nil||bars!=nil||calls.Load()!=3{t.Fatal("missing factor fallback",e)}
}

func TestV3ChartSessionRevisionAndGap(t *testing.T){
	d,_,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:=func(n string)string{return "e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+"."+n}
	var phase atomic.Int32
	var factors atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch q.URL.Path{
		case "/v3/factors":
			factors.Add(1)
			w.Header().Set("X-Factor-SHA256",pin)
			_,_=w.Write(raw)
		case "/v3/snapshot":
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor("60")[2:]+".60","event_cursor":cursor("60"),"bars":rows})
		case "/v3/revisions":
			switch phase.Add(1){
			case 1:
				if q.URL.Query().Get("cursor")!=cursor("60"){t.Error("wrong initial cursor")}
				o:=rows[10]
				o.Bar.High="180"
				o.Revision,o.CommitID="2","61"
				_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":cursor("61"),"events":[]any{map[string]any{"event_id":"61","type":"bar.revised","observation":o}},"more":false})
			case 2:
				if q.URL.Query().Get("cursor")!=cursor("61"){t.Error("wrong committed cursor")}
				_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":cursor("61"),"events":[]any{},"more":false})
			default:w.WriteHeader(409)
			}
		default:t.Error("unexpected path",q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-token-123"}
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	before,e:=s.bars(ctx,s.prior)
	if e!=nil||before[10].H!=151{t.Fatal(e)}
	after,changed,e:=s.poll(ctx)
	if e!=nil||!changed||after[10].H!=180||before[10].H!=151||s.pin!=pin{t.Fatal(changed,e)}
	after,changed,e=s.poll(ctx)
	if e!=nil||changed||after!=nil{t.Fatal(changed,e)}
	after,changed,e=s.poll(ctx)
	if e==nil||changed||after!=nil||s.prior.Cursor!=cursor("61")||factors.Load()!=1{t.Fatal(changed,e)}
}

func TestV3ChartAggregateCompleteBuckets(t *testing.T){
	bars:=make([]market.Bar,12)
	ends:=make([]int64,len(bars))
	for i:=range bars{
		at:=int64(i+4)*60_000
		bars[i]=market.Bar{T:at,O:float64(100+i),H:float64(102+i),L:float64(99+i),C:float64(101+i),V:2}
		ends[i]=at+60_000
	}
	got,e:=aggregateV3ChartBars(bars,ends,"5m",20*60_000)
	if e!=nil||len(got)!=2||got[0].T!=300000||got[0].O!=101||got[0].H!=107||got[0].L!=100||got[0].C!=106||got[0].V!=10||got[0].Finality!=market.FinalityUnknown{t.Fatal(got,e)}
	// Missing close, missing minute, or not yet closed: never manufacture a bucket.
	ends[2]=0
	got,e=aggregateV3ChartBars(bars,ends,"5m",20*60_000)
	if e!=nil||len(got)!=1||got[0].T!=600000{t.Fatal(got,e)}
	got,e=aggregateV3ChartBars(bars,ends,"5m",14*60_000)
	if e!=nil||len(got)!=0{t.Fatal(got,e)}
}

func TestV3ExplicitHistoryRange(t *testing.T){
	d,_,_,r:=nativeV3Fixture(t)
	const day=int64(86400000)
	r.Factors.Interval=v3feed.Interval{Start:day,End:day*32}
	r.Factors.Bands=[]v3feed.FactorBand{{Interval:r.Factors.Interval,Factor:"1"}}
	r.Factors.KnownAt=r.Factors.Interval.End+1
	r.RegisteredAt=r.Factors.KnownAt+1
	raw,pin:=v3TestFactors(t,r)
	now:=time.UnixMilli(r.RegisteredAt+1)
	for _,tc:=range []struct{days int;start int64}{{1,31*day},{7,25*day},{31,day}}{
		got,i,e:=v3feed.ResolveForwardWindow(raw,pin,d,tc.days,now)
		if e!=nil||got!=d||i.Start!=tc.start||i.End!=32*day{t.Fatal(tc,got,i,e)}
	}
	// A shorter factor record clamps the selected history, never extrapolates.
	r.Factors.Interval.Start=30*day
	r.Factors.Bands[0].Interval=r.Factors.Interval
	raw,pin=v3TestFactors(t,r)
	_,i,e:=v3feed.ResolveForwardWindow(raw,pin,d,31,now)
	if e!=nil||i!=r.Factors.Interval{t.Fatal(i,e)}
	for _,v:=range []string{"0","32","-1","07"," 7","x"}{
		if _,e:=v3ChartHistoryDays(v);e==nil{t.Fatal(v)}
	}
	if n,e:=v3ChartHistoryDays("");e!=nil||n!=7{t.Fatal(n,e)}
	for _,n:=range []int{1,7,31}{if got,e:=v3ChartHistoryDays(strconv.Itoa(n));e!=nil||got!=n{t.Fatal(got,e)}}
}

func TestV3HistoryRangeWireRequest(t *testing.T){
	d,_,_,r:=nativeV3Fixture(t)
	const day=int64(86400000)
	r.Factors.Interval=v3feed.Interval{Start:day,End:32*day}
	r.Factors.Bands=[]v3feed.FactorBand{{Interval:r.Factors.Interval,Factor:"1"}}
	r.Factors.KnownAt=r.Factors.Interval.End+1
	r.RegisteredAt=r.Factors.KnownAt+1
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".0"
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		switch q.URL.Path{
		case "/v3/factors":
			w.Header().Set("X-Factor-SHA256",pin)
			_,_=w.Write(raw)
		case "/v3/snapshot":
			if q.URL.Query().Get("from")!=strconv.FormatInt(day,10)||q.URL.Query().Get("to")!=strconv.FormatInt(32*day,10){t.Error("wrong requested range")}
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".0","event_cursor":cursor,"bars":[]v3feed.Observation{}})
		default:t.Error("unexpected endpoint",q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-token-123",historyDays:"32"}
	if s,e:=v.open(context.Background(),"US:AAPL","1m",0,10000);e==nil||s!=nil||calls.Load()!=0{t.Fatal(s,e,calls.Load())}
	v.historyDays="31"
	s,e:=v.open(context.Background(),"US:AAPL","1m",0,10000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	if s.prior.Interval!=r.Factors.Interval||s.pin!=pin||calls.Load()!=2{t.Fatal(s.prior.Interval,calls.Load())}
}

func TestV3DailyHistoryDaysSeparateFromMinute(t *testing.T){
	for _,tc:=range []struct{minute,daily,iv string;want int;ok bool}{
		{"","","1d",31,true},{"14","","1d",14,true},{"7","730","1d",730,true},
		{"7","730","1m",7,true},{"32","","1d",0,false},{"7","731","1d",0,false},
		{"7","0730","1d",0,false},{"","0","1d",0,false},
	}{
		n,e:=v3ChartDaysForPeriod(tc.minute,tc.daily,tc.iv)
		if (e==nil)!=tc.ok||n!=tc.want{t.Fatal(tc,n,e)}
	}
}

func TestV3LongPeriodHistoryDefaults(t *testing.T){
	for _,iv:=range []string{"1w","1M"}{
		if n,e:=v3ChartDaysForPeriod("","",iv);e!=nil||n!=730{t.Fatal(iv,n,e)}
		if n,e:=v3ChartDaysForPeriod("7","365",iv);e!=nil||n!=365{t.Fatal(iv,n,e)}
		if _,e:=v3ChartDaysForPeriod("7","731",iv);e==nil{t.Fatal(iv)}
	}
}
