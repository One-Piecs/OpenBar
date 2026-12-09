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
	t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","forward")
	t.Setenv("OPENBAR_V3_EXPECTED_SCOPE","")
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
		{0,[]string{"-symbol","US:AAPL","-expect-scope","wrong"},"expected_scope_mismatch",2,false},
		{0,[]string{"-symbol","US:AAPL","-expect-factor-sha256",strings.Repeat("0",64)},"expected_factor_pin_mismatch",2,false},
		{0,[]string{"-symbol","US:AAPL","-expect-scope",d.Scope,"-expect-factor-sha256",pin},"chart_cache_readable",3,true},
		{0,[]string{"-symbol","US:AAPL","-max-bar-age-seconds","1"},"last_bar_age_exceeded",3,false},
	}{
		mode.Store(tc.mode);calls.Store(0)
		var out bytes.Buffer
		e:=runV3Doctor(context.Background(),append([]string{"-hub",srv.URL},tc.args...),"synthetic-token-123",&out,&out)
		var report v3DoctorReport
		if (e==nil)!=tc.ok||json.Unmarshal(out.Bytes(),&report)!=nil||report.Status!=tc.status||calls.Load()!=tc.calls||report.ProviderRequests!=0||report.Coverage!="unknown"||strings.Contains(out.String(),"synthetic-token-123"){t.Fatal(tc,e,out.String(),calls.Load())}
		if tc.status=="chart_cache_readable"&&(report.ChartBars!=60||report.FactorSHA256!=pin||report.LastBarAgeSeconds==nil){t.Fatal(report)}
		if tc.status=="chart_cache_readable"&&len(tc.args)>2&&(!report.ScopeChecked||!report.FactorPinChecked){t.Fatal(report)}
		if tc.status=="last_bar_age_exceeded"&&(report.LastBarAgeSeconds==nil||*report.LastBarAgeSeconds<=1){t.Fatal(report)}
	}
	calls.Store(0)
	t.Setenv("OPENBAR_V3_EXPECTED_SCOPE","wrong")
	v:=newV3ChartFeed(false);v.base=srv.URL;v.token="synthetic-token-123"
	if s,e:=v.open(context.Background(),"US:AAPL","1m",0,1000);e!=errV3ChartScope||s!=nil||calls.Load()!=1{t.Fatal(s,e,calls.Load())}
	t.Setenv("OPENBAR_V3_EXPECTED_SCOPE","")
	calls.Store(0)
	var out bytes.Buffer
	if e:=runV3Doctor(context.Background(),[]string{"-hub",srv.URL,"-symbol","HKEX:00700","-session","all"},"synthetic-token-123",&out,&out);e==nil||calls.Load()!=0{t.Fatal(e,calls.Load())}
}


func TestV3DoctorPermissionOnly(t *testing.T){
	token:="synthetic-token-123"
	var calls atomic.Int32
	var mode atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="GET"||r.URL.RequestURI()!="/health?permissions=1"||r.Header.Get("Authorization")!="Bearer "+token{t.Error("unexpected permission request")}
		body:=`{"status":"running","permissions":{"state":"profile_reported","source":"sdk_raw_profile","observed_at":"2026-12-09T00:00:00Z","quote_level":"fixture","raw_profile_available":true,"packages":[{"key":"US","name":"Fixture US","end_at":"2027-01-01T00:00:00Z"}],"markets":[] }}`
		if mode.Load()==1{body=`{"status":"auth_required","permissions":{"state":"auth_required","source":"none","packages":[],"markets":[]}}`}
		if mode.Load()==3{body=strings.Replace(body,"\"markets\":[]","\"markets\":[],\"member_id\":987654321",1)}
		if mode.Load()==2{body=`{"status":"running","permissions":{"state":"profile_reported","source":"none","packages":[],"markets":[]}}`}
		w.Write([]byte(body))
	}))
	defer s.Close()
	for i,want:=range []string{"profile_reported","auth_required","permissions_unavailable","permissions_unavailable"}{
		mode.Store(int32(i));calls.Store(0)
		var out bytes.Buffer
		e:=runV3Doctor(context.Background(),[]string{"-hub",s.URL,"-permissions"},token,&out,&out)
		var report v3DoctorReport
		if (e==nil)!=(i==0)||json.Unmarshal(out.Bytes(),&report)!=nil||report.Status!=want||report.ProviderRequests!=0||calls.Load()!=1||strings.Contains(out.String(),token)||strings.Contains(out.String(),"987654321"){t.Fatal(e,out.String(),calls.Load())}
	}
	calls.Store(0)
	var out bytes.Buffer
	if e:=runV3Doctor(context.Background(),[]string{"-hub",s.URL,"-permissions","-symbol","US:AAPL"},token,&out,&out);e==nil||calls.Load()!=0{t.Fatal("combined request admitted")}
	if e:=runV3Doctor(context.Background(),[]string{"-hub","https://192.168.4.5:44431","-permissions"},token,&out,&out);e==nil{t.Fatal("remote permission probe admitted")}
}
