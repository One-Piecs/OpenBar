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
)

func TestV3PreviewHubFactorDiscovery(t *testing.T){
	t.Setenv("OPENBAR_V3_FACTOR_FILE","")
	t.Setenv("OPENBAR_V3_FACTOR_SHA256","")
	d,i,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	var factors,snapshots atomic.Int32
	var bad atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		if q.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("missing authorization")}
		switch q.URL.Path{
		case "/v3/factors":
			factors.Add(1)
			if q.URL.RawQuery!="symbol=AAPL.US"{t.Error(q.URL)}
			w.Header().Set("X-Factor-SHA256",pin)
			if bad.Load(){w.Header().Set("X-Factor-SHA256",strings.Repeat("0",64))}
			_,_=w.Write(raw)
		case "/v3/snapshot":
			snapshots.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
		default:
			t.Error("unexpected route",q.URL)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	args:=[]string{"-hub",srv.URL,"-symbol","AAPL.US","-allow-persist","-checkpoint-dir",t.TempDir()}
	var out,stderr bytes.Buffer
	run:=func(a []string)error{return runV3ResearchPreview(context.Background(),a,"synthetic-token-123",&out,&stderr)}
	bad.Store(true)
	if e:=run(args);e==nil||snapshots.Load()!=0||out.Len()!=0{t.Fatal(e)}
	bad.Store(false)
	if e:=run(append(append([]string{},args...),"-scope","other"));e==nil||snapshots.Load()!=0{t.Fatal(e)}
	if e:=run(args);e!=nil{t.Fatal(e,stderr.String())}
	var report v3NativeReport
	if e:=json.Unmarshal(out.Bytes(),&report);e!=nil||report.FactorOrigin!="authenticated_local_hub"||report.Identity.FactorRecordSHA256!=pin||report.Interval!=i||report.Dataset.Scope!=d.Scope||factors.Load()!=3||snapshots.Load()!=1{t.Fatal(report,e)}
}
