package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestMarketScopedHTTPAndSocketFailuresRetainHealthyGeneration(t *testing.T){
	var healthy atomic.Bool
	healthy.Store(true)
	primary:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/meta"&&healthy.Load(){fmt.Fprint(w,`{"ready":true,"status":"connected"}`);return}
		w.WriteHeader(503)
	}))
	defer primary.Close()
	var secondaryReads atomic.Int32
	secondary:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/meta"{fmt.Fprint(w,`{"ready":true,"status":"connected"}`);return}
		secondaryReads.Add(1)
		fmt.Fprint(w,`{"ok":true}`)
	}))
	defer secondary.Close()
	r:=NewLongbridgeResolver(LongbridgeResolverConfig{LocalURL:primary.URL,LocalTokenSet:true,ManualURL:secondary.URL},nil)
	h:=NewLongbridgeWithResolver(nil,r)
	ep,err:=r.Resolve(t.Context())
	if err!=nil{t.Fatal(err)}
	scope:=&ChartEndpointScope{}
	if err:=h.verifyHistoryEndpoint(scope.Context(t.Context()),ep);err!=nil{t.Fatal(err)}
	for i:=0;i<3;i++{
		var out map[string]any
		if err:=h.get(t.Context(),"/v1/news",url.Values{},&out);err==nil{t.Fatal("scoped request error hidden")}
		if err:=h.streamAt(t.Context(),ep,map[string]any{"action":"subscribe"},func([]byte)error{return nil});err==nil{t.Fatal("socket failure hidden")}
		if !scope.Current()||!h.endpointCurrent(ep)||secondaryReads.Load()!=0{t.Fatal("healthy Hub generation was retired")}
	}
	healthy.Store(false)
	var out map[string]any
	if err:=h.get(t.Context(),"/v1/news",nil,&out);err!=nil{t.Fatal("actual failure did not fail over",err)}
	if scope.Current()||r.SelectedSource()!=LongbridgeSourceManual||secondaryReads.Load()!=1{t.Fatal("failed service not retired")}
}

func TestMarketCancelledResolveDoesNotRetireHealthyGeneration(t *testing.T){
	var block atomic.Bool
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if block.Load(){<-r.Context().Done();return}
		fmt.Fprint(w,`{"ready":true,"status":"connected"}`)
	}))
	defer srv.Close()
	r:=NewLongbridgeResolver(LongbridgeResolverConfig{LocalURL:srv.URL,LocalTokenSet:true},nil)
	h:=NewLongbridgeWithResolver(nil,r)
	ep,err:=r.Resolve(t.Context())
	if err!=nil{t.Fatal(err)}
	r.mu.Lock();r.checkedAt=time.Time{};r.mu.Unlock()
	block.Store(true)
	ctx,cancel:=context.WithTimeout(t.Context(),30*time.Millisecond)
	defer cancel()
	if _,err:=r.Resolve(ctx);err==nil{t.Fatal("cancelled probe succeeded")}
	if !h.endpointCurrent(ep){t.Fatal("cancelled caller retired shared endpoint")}
}
