package v3feed

import(
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)
func TestPermissionProbeLocalExplicit(t *testing.T){
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="POST"||r.URL.RequestURI()!="/v3/permissions/probe?symbol=AAPL.US"||r.Header.Get("Authorization")!="Bearer fixture-private-token"||r.ContentLength!=0{t.Error("unexpected request")}
		w.Write([]byte(`{"symbol":"AAPL.US","state":"quote_access_observed","observed_at":"2026-12-09T00:00:00Z","quote_event_at":1796780000000,"provider_attempted":true,"realtime_verified":false}`))
	}))
	defer s.Close()
	c,e:=New(s.URL,"fixture-private-token",1);if e!=nil{t.Fatal(e)};defer c.Close()
	if _,e=c.ProbePermission(context.Background(),"AAPL.US,MSFT.US");e==nil||calls.Load()!=0{t.Fatal("list admitted")}
	v,e:=c.ProbePermission(context.Background(),"AAPL.US")
	if e!=nil||v.State!="quote_access_observed"||v.RealtimeVerified||calls.Load()!=1{t.Fatal(v,e,calls.Load())}
	c.remote=true
	if _,e=c.ProbePermission(context.Background(),"AAPL.US");e==nil||calls.Load()!=1{t.Fatal("remote admitted")}
}
