package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3DoctorReadOnly(t *testing.T){
	t.Setenv("OPENBAR_V3_HISTORY_DAYS","")
	t.Setenv("OPENBAR_V3_DAILY_HISTORY_DAYS","")
	d,_,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	var calls atomic.Int32
	var mode atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		if q.Method!="GET"||q.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("unexpected request")}
		switch q.URL.Path{
		case "/v3/capabilities":
			_=json.NewEncoder(w).Encode(v3feed.Capabilities{Protocol:3,Mode:"cache_only",Source:"longbridge",Basis:"date-v1",Snapshot:true,RevisionHTTP:true,RevisionWS:true,Factors:mode.Load()!=1,ProviderStatus:"unknown",MinuteMaxDays:31,NativeMaxDays:730,SyncMaxDays:31})
		case "/v3/factors":
			if mode.Load()==2{w.WriteHeader(404);return}
			w.Header().Set("X-Factor-SHA256",pin);_,_=w.Write(raw)
		case "/v3/snapshot":
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
		default:t.Error("unexpected endpoint",q.URL.Path);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	for _,tc:=range []struct{mode int32;args []string;status string;calls int32;ok bool}{
		{0,nil,"configuration_only",1,true},
		{1,[]string{"-symbol","US:AAPL"},"factor_service_disabled",1,false},
		{2,[]string{"-symbol","US:AAPL"},"factor_unavailable_or_invalid",2,false},
		{0,[]string{"-symbol","US:AAPL"},"chart_cache_readable",3,true},
	}{
		mode.Store(tc.mode);calls.Store(0)
		var out bytes.Buffer
		e:=runV3Doctor(context.Background(),append([]string{"-hub",srv.URL},tc.args...),"synthetic-token-123",&out,&out)
		var report v3DoctorReport
		if (e==nil)!=tc.ok||json.Unmarshal(out.Bytes(),&report)!=nil||report.Status!=tc.status||calls.Load()!=tc.calls||report.ProviderRequests!=0||report.Coverage!="unknown"||strings.Contains(out.String(),"synthetic-token-123"){t.Fatal(tc,e,out.String(),calls.Load())}
		if tc.status=="chart_cache_readable"&&(report.ChartBars!=60||report.FactorSHA256!=pin){t.Fatal(report)}
	}
	calls.Store(0)
	var out bytes.Buffer
	if e:=runV3Doctor(context.Background(),[]string{"-hub",srv.URL,"-symbol","HKEX:00700","-session","all"},"synthetic-token-123",&out,&out);e==nil||calls.Load()!=0{t.Fatal(e,calls.Load())}
}
