package market

import(
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMarketReferenceCacheSharedAndEndpointScoped(t *testing.T){
	day:=time.Date(2026,12,9,10,0,0,0,newYork).Unix()
	prev:=time.Date(2026,12,8,12,0,0,0,newYork).Unix()
	var daily atomic.Int32
	server:=func(price int)*httptest.Server{return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/v1/quote":fmt.Fprintf(w,`{"fresh":true,"cacheHitCount":0,"streamHitCount":0,"quotes":[{"symbol":"AAPL.US","time":%d,"lastDone":110}]}`,day)
		case "/v1/kline":
			daily.Add(1)
			fmt.Fprintf(w,`{"candles":[{"time":%d,"open":%d,"high":%d,"low":%d,"close":%d}]}`,prev,price,price,price,price)
		default:w.WriteHeader(404)
		}
	}))}
	a,b:=server(99),server(88)
	defer a.Close();defer b.Close()
	resolver:=NewLongbridgeResolver(LongbridgeResolverConfig{},nil)
	install:=func(s *httptest.Server,gen uint64)LongbridgeEndpoint{
		ep:=LongbridgeEndpoint{Source:LongbridgeSourceLocal,Base:s.URL,generation:gen}
		resolver.mu.Lock()
		resolver.active,resolver.checkedAt,resolver.generation=&ep,time.Now(),gen
		resolver.mu.Unlock()
		return ep
	}
	ep:=install(a,1)
	h:=Longbridge{HTTP:a.Client(),Resolver:resolver}
	got,err:=h.FreshQuotes(t.Context(),[]string{"US:AAPL"})
	if err!=nil||len(got)!=1||got[0].Open!=0||daily.Load()!=0{t.Fatalf("fresh blocked on reference: %+v %v",got,err)}
	var wg sync.WaitGroup
	for range 12{
		wg.Go(func(){
			if p:=h.referenceAt(t.Context(),h.referenceCache(),ep,"US:AAPL","2026-12-09",false);p!=99{t.Errorf("reference=%v",p)}
		})
	}
	wg.Wait()
	got,err=h.Quotes(t.Context(),[]string{"US:AAPL"})
	if err!=nil||len(got)!=1||got[0].Open!=99||daily.Load()!=1{t.Fatalf("shared cache=%+v err=%v calls=%d",got,err,daily.Load())}
	got,err=h.FreshQuotes(t.Context(),[]string{"US:AAPL"})
	if err!=nil||len(got)!=1||got[0].Open!=99||daily.Load()!=1{t.Fatalf("fresh cache=%+v %v",got,err)}
	newEP:=install(b,2)
	if p:=h.referenceAt(t.Context(),h.referenceCache(),ep,"US:AAPL","2026-12-09",false);p!=0{t.Fatal("old endpoint reference published")}
	resolver.ReportFailure(ep)
	if !h.endpointCurrent(newEP){t.Fatal("late failure invalidated replacement")}
	got,err=h.Quotes(t.Context(),[]string{"US:AAPL"})
	if err!=nil||len(got)!=1||got[0].Open!=88||daily.Load()!=2{t.Fatalf("cross endpoint reference=%+v %v calls=%d",got,err,daily.Load())}
	install(b,3)
	got,err=h.FreshQuotes(t.Context(),[]string{"US:AAPL"})
	if err!=nil||len(got)!=1||got[0].Open!=0{t.Fatalf("same URL old generation cache reused: %+v %v",got,err)}
}

func TestMarketReferenceCacheCancellationDoesNotPoisonNextRequest(t *testing.T){
	var c hubReferenceCache
	key:=hubReferenceKey{id:"US:AAPL",day:"2026-12-09"}
	ctx,cancel:=context.WithCancel(t.Context())
	if got:=c.load(ctx,key,func(context.Context)(float64,bool){cancel();return 0,false});got!=0{t.Fatal(got)}
	if got:=c.load(t.Context(),key,func(context.Context)(float64,bool){return 99,true});got!=99{t.Fatal("cancelled owner poisoned cache")}
}
