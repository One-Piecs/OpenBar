package main

import(
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"candle/market"
	"candle/market/v3feed"
)

func TestV3RawMinuteDefaultAndWindowReplacement(t *testing.T){
	t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","")
	t.Setenv("OPENBAR_V3_EXPECTED_SCOPE","")
	t.Setenv("OPENBAR_V3_HISTORY_DAYS","1")
	// This fixture intentionally exercises the explicit full-window path.
	t.Setenv("OPENBAR_V3_INCREMENTAL_RAW_ROLL","0")
	now:=time.Now()
	at:=now.Truncate(time.Minute).Add(-10*time.Minute).UnixMilli()
	d:=v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Basis:"date-v1",Scope:"synthetic"}
	rows:=make([]v3feed.Observation,5)
	for j:=range rows{
		start:=at+int64(j)*60000
		rows[j]=v3feed.Observation{Bar:v3feed.Bar{OpenAt:start,Open:"100",High:"105",Low:"98",Close:"103",Volume:10},ReceivedAt:start+60001,Revision:"1",CommitID:strconv.Itoa(j+1)}
	}
	key,_:=json.Marshal(d)
	var phase,calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="GET"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("wrong request")}
		switch r.URL.Path{
		case "/v3/capabilities":
			_=json.NewEncoder(w).Encode(v3feed.Capabilities{Protocol:3,Mode:"cache_only",Source:"longbridge",Basis:"date-v1",Snapshot:true,RevisionHTTP:true,RevisionWS:true,Factors:false,ProviderStatus:"unknown",MinuteMaxDays:31,NativeMaxDays:730,SyncMaxDays:31})
		case "/v3/snapshot":
			if r.URL.Query().Get("adjustment")!="none"||r.URL.Query().Get("period")!="1m"{t.Error(r.URL)}
			id,db,got:="5","a",rows
			if phase.Load()==1{got=rows[1:]}
			if phase.Load()==2{db="b"}
			if phase.Load()==3{
				got=append([]v3feed.Observation(nil),rows...)
				o:=got[0];o.Bar.High="104";o.Revision="2";o.CommitID="6";o.ReceivedAt++
				got[0]=o;id="6"
			}
			cur:="e1."+strings.Repeat(db,32)+"."+v3TestDigest(key)+"."+id
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cur[2:]+"."+id,"event_cursor":cur,"bars":got})
		default:t.Error("unexpected endpoint",r.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=newV3ChartFeed(false);v.base=srv.URL;v.token="synthetic-token-123"
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	if !s.rawMinute||s.pin!=""||s.prior.Dataset!=d||calls.Load()!=1{t.Fatal(s.prior,calls.Load())}
	b,e:=s.bars(ctx,s.prior);if e!=nil||len(b)!=5||b[0].H!=105||b[0].Finality!=market.FinalityUnknown{t.Fatal(b,e)}
	// Move the initial window back a minute (still contains all rows), then
	// simulate an atomic advancing snapshot without sleeping or using a provider.
	s.prior.Interval.End-=60000;s.prior.Interval.Start-=60000
	old:=s.prior
	for _,p:=range []int32{1,2}{
		phase.Store(p)
		if x,changed,e:=s.rollRawMinute(ctx,now);e==nil||changed||x!=nil||s.prior.Cursor!=old.Cursor||s.prior.Interval!=old.Interval{t.Fatal(p,x,changed,e)}
	}
	phase.Store(3)
	x,changed,e:=s.rollRawMinute(ctx,now)
	if e!=nil||!changed||x[0].H!=104||b[0].H!=105||s.prior.Cursor==old.Cursor{t.Fatal(x,changed,e)}
	s.interval="5m"
	// Exact complete five-minute group even with unknown provider CloseAt.
	// Use an aligned fixture, independent of wall-clock minute offset.
	p:=s.prior
	p.Bars=append([]v3feed.Observation(nil),rows...)
	base:=at/300000*300000
	for j:=range p.Bars{p.Bars[j].Bar.OpenAt=base+int64(j)*60000;p.Bars[j].ReceivedAt=p.Bars[j].Bar.OpenAt+60001}
	p.Cursor="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".5"
	x,e=s.rawBars(ctx,p,now)
	if e!=nil||len(x)!=1||x[0].V!=50||x[0].Finality!=market.FinalityUnknown{t.Fatal(x,e)}
	phase.Store(0)
	var out bytes.Buffer
	e=runV3Doctor(ctx,[]string{"-hub",srv.URL,"-symbol","US:AAPL"},"synthetic-token-123",&out,&out)
	var report v3DoctorReport
	if e!=nil||json.Unmarshal(out.Bytes(),&report)!=nil||report.Adjustment!="none"||report.FactorSHA256!=""||report.ChartBars!=5{t.Fatal(e,out.String())}
	v.expectedScope="other"
	if s,e=v.open(ctx,"US:AAPL","1m",0,1000);e==nil||s!=nil{t.Fatal("foreign scope admitted")}
}
