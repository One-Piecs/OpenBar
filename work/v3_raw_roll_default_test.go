package main

import(
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"strconv"
	"testing"
	"time"
	"candle/market/v3feed"
)

func TestRawRollDefaultAndExplicitRollback(t *testing.T){
	for _,mode:=range []string{"","1","0","invalid"}{
		t.Run("mode="+mode,func(t *testing.T){
			t.Setenv("OPENBAR_V3_INCREMENTAL_RAW_ROLL",mode)
			t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","")
			t.Setenv("OPENBAR_V3_EXPECTED_SCOPE","")
			t.Setenv("OPENBAR_V3_HISTORY_DAYS","1")
			now:=time.Now()
			at:=now.Truncate(time.Minute).Add(-4*time.Minute).UnixMilli()
			d:=v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"synthetic",Basis:"date-v1"}
			row:=v3feed.Observation{Bar:v3feed.Bar{OpenAt:at,Open:"100",High:"105",Low:"98",Close:"103",Volume:10},ReceivedAt:at+60001,Revision:"1",CommitID:"1"}
			key,_:=json.Marshal(d)
			cur:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".1"
			calls:=0
			var from string
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls++
				if r.URL.Path!="/v3/snapshot"{t.Error(r.URL);w.WriteHeader(500);return}
				from=r.URL.Query().Get("from")
				rows:=[]v3feed.Observation{row}
				// A default tail load must not resend the retained row.
				if calls==2&&mode!="0"{rows=[]v3feed.Observation{}}
				_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cur[2:]+".1","event_cursor":cur,"bars":rows})
			}));defer srv.Close()
			v:=newV3ChartFeed(false);v.base=srv.URL;v.token="synthetic-token-123"
			ctx:=context.Background()
			s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
			if mode=="invalid"{if e==nil||calls!=0{t.Fatal(e,calls)};return}
			if e!=nil{t.Fatal(e)};defer s.client.Close()
			if s.incrementalRawRoll!=(mode!="0"){t.Fatal("mode mismatch")}
			s.prior.Interval.End-=60000;s.prior.Interval.Start-=60000
			priorEnd:=s.prior.Interval.End
			b,changed,e:=s.rollRawMinute(ctx,time.Now())
			if e!=nil||!changed||len(b)!=1||b[0].H!=105||calls!=2{t.Fatal(b,changed,e,calls)}
			if mode!="0"&&from!=strconv.FormatInt(priorEnd,10){t.Fatal("not a tail request",from,priorEnd)}
		})
	}
}
