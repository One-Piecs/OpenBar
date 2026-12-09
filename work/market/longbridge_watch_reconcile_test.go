package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestMarketWatchReconcilesSilentLastPushWithoutReconnect(t *testing.T){
	var sockets,pulls atomic.Int32
	seeded:=make(chan struct{})
	secondPull:=make(chan struct{})
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/quote"{
			select{case <-seeded:case <-r.Context().Done():return}
			if pulls.Add(1)==2{close(secondPull)}
			if r.URL.Query().Get("fresh")!="1"||r.URL.Query().Get("symbols")!="700.HK,9988.HK"{t.Errorf("unexpected query %s",r.URL.RawQuery)}
			fmt.Fprint(w,`{"fresh":true,"cacheHitCount":0,"streamHitCount":0,"quotes":[{"symbol":"700.HK","lastDone":102,"time":1796825102},{"symbol":"9988.HK","lastDone":200,"time":1796825100}]}`)
			return
		}
		c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		sockets.Add(1)
		for _,x:=range []struct{sym string;price int}{{"700.HK",100},{"9988.HK",200}}{
			if wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","symbol":x.sym,"data":map[string]any{"lastDone":x.price,"time":1796825100}})!=nil{return}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{}}
	live,recovered:=make(chan Ticker,8),make(chan Ticker,8)
	fn:=func(q Ticker){live<-q}
	p:=newHubWatchReferencePool(ctx,h,fn)
	p.recovered=func(q Ticker){recovered<-q}
	p.recoveryInterval=100*time.Millisecond
	members:=[]*hubWatchMember{{id:"HKEX:00700",hub:"700.HK"},{id:"HKEX:09988",hub:"9988.HK"}}
	done:=make(chan struct{})
	go func(){h.watchBatch(ctx,members,p,fn,hubWatchSeedWait);close(done)}()
	defer func(){cancel();<-done;p.workers.Wait()}()
	for range 2{select{case <-live:case <-ctx.Done():t.Fatal("missing live seed")}}
	close(seeded)
	select{
	case q:=<-recovered:if q.Symbol!="HKEX:00700"||q.Last!=102{t.Fatalf("wrong recovery %+v",q)}
	case <-ctx.Done():t.Fatal("silent last push not repaired")
	}
	select{case <-secondPull:case <-ctx.Done():t.Fatal("periodic audit did not rearm")}
	select{case q:=<-recovered:t.Fatalf("unchanged snapshot republished %+v",q);case <-time.After(150*time.Millisecond):}
	if sockets.Load()!=1||pulls.Load()<2{t.Fatalf("sockets=%d pulls=%d",sockets.Load(),pulls.Load())}
}

func TestMarketWatchRecoveryRevisionAndFreshness(t *testing.T){
	ctx,cancel:=context.WithCancel(t.Context())
	defer cancel()
	h:=Longbridge{}
	ep:=LongbridgeEndpoint{}
	var got []Ticker
	p:=newHubWatchReferencePool(ctx,h,func(Ticker){})
	defer func(){cancel();p.workers.Wait()}()
	p.recovered=func(q Ticker){got=append(got,q)}
	m:=&hubWatchMember{id:"HKEX:00700",hub:"700.HK"}
	m.begin(ep)
	q:=func(at int64,price float64)hubQuote{return hubQuote{Symbol:"700.HK",Time:at,Last:&price}}
	m.consume(ctx,hubWatchQuoteFrame{Type:"quote",Data:q(10,100)},p,func(Ticker){})
	cut:=m.revision
	m.consume(ctx,hubWatchQuoteFrame{Type:"quote",Data:q(10,101)},p,func(Ticker){})
	m.reconcile(ctx,ep,cut,q(10,100),p)
	m.reconcile(ctx,ep,cut,q(9,99),p)
	if len(got)!=0{t.Fatal("concurrent same-second or older push overwritten")}
	m.reconcile(ctx,ep,cut,q(11,102),p)
	if len(got)!=1||got[0].Last!=102{t.Fatalf("strictly newer snapshot rejected %+v",got)}
	m.reconcile(ctx,ep,m.revision,q(11,102),p)
	if len(got)!=1{t.Fatal("unchanged snapshot emitted again")}
	m.end()
	m.reconcile(ctx,ep,m.revision,q(12,103),p)
	if len(got)!=1{t.Fatal("ended member accepted recovery")}
	zero,one:=0,1
	for _,r:=range []hubQuoteSnapshotResponse{{},{Fresh:true},{Fresh:true,CacheHits:&one,StreamHits:&zero},{Fresh:true,CacheHits:&zero,StreamHits:&one}}{
		if r.verifiedFresh(){t.Fatal("unverified response accepted")}
	}
	if !(hubQuoteSnapshotResponse{Fresh:true,CacheHits:&zero,StreamHits:&zero}).verifiedFresh(){t.Fatal("fresh response rejected")}
}
