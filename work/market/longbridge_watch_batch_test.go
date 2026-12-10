package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestMarketWatchMultiplex480(t *testing.T){
	var mu sync.Mutex
	var sizes []int
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req struct{Symbols []string `json:"symbols"`}
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		mu.Lock();sizes=append(sizes,len(req.Symbols));mu.Unlock()
		for _,sym:=range req.Symbols{
			if wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","symbol":sym,"data":map[string]any{"symbol":sym,"lastDone":100,"prevClose":99,"time":1796825100}})!=nil{return}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{}}
	var ids []string
	for i:=1;i<=480;i++{ids=append(ids,fmt.Sprintf("HKEX:%05d",i))}
	ctx,cancel:=context.WithTimeout(t.Context(),10*time.Second)
	defer cancel()
	got:=make(chan Ticker,480)
	done:=make(chan error,1)
	go func(){done<-h.Watch(ctx,ids,func(q Ticker){select{case got<-q:case <-ctx.Done():}})}()
	seen:=map[string]bool{}
	for len(seen)<480{
		select{case q:=<-got:
			if q.Last!=100||seen[q.Symbol]{t.Fatalf("unexpected or duplicate quote %+v",q)}
			seen[q.Symbol]=true
		case <-ctx.Done():t.Fatalf("delivered %d/480",len(seen))}
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(sizes)!=10{t.Fatalf("socket groups=%v",sizes)}
	for _,n:=range sizes{if n>50{t.Fatalf("oversize group %d",n)}}
}

func TestMarketWatchReferenceDoesNotBlockLatestPrice(t *testing.T){
	day:=time.Date(2026,12,9,10,0,0,0,newYork).Unix()
	prev:=time.Date(2026,12,8,12,0,0,0,newYork).Unix()
	started,release:=make(chan struct{}),make(chan struct{})
	var requests atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/kline"{
			if requests.Add(1)==1{close(started)}
			select{case <-release:case <-r.Context().Done():return}
			fmt.Fprintf(w,`{"candles":[{"time":%d,"open":90,"high":100,"low":89,"close":99}]}`,prev)
			return
		}
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		for i:=0;i<3;i++{
			kind:="quote";if i==0{kind="quote_snapshot"}
			if wsjson.Write(r.Context(),c,map[string]any{"type":kind,"symbol":"AAPL.US","data":map[string]any{"lastDone":100+i,"time":day+int64(i),"tradeSession":"Intraday"}})!=nil{return}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(t.Context(),5*time.Second)
	defer cancel()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{}}
	got:=make(chan Ticker,8)
	done:=make(chan error,1)
	go func(){done<-h.Watch(ctx,[]string{"US:AAPL"},func(q Ticker){got<-q})}()
	select{case <-started:case <-ctx.Done():t.Fatal("reference not started")}
	for i:=0;i<3;i++{
		select{case q:=<-got:
			if q.Last!=float64(100+i)||q.Open!=0{t.Fatalf("unresolved reference delayed or guessed: %+v",q)}
		case <-ctx.Done():t.Fatal("price blocked behind reference")}
	}
	close(release)
	select{case q:=<-got:
		if q.Last!=102||q.Open!=99||q.ExchangeTime!=(day+2)*1000{t.Fatalf("enriched wrong revision %+v",q)}
	case <-ctx.Done():t.Fatal("quiet latest quote not enriched")}
	cancel()
	<-done
	if requests.Load()!=1{t.Fatalf("duplicate daily requests=%d",requests.Load())}
}

type watchSeedFallback struct{hubFallback}
func(*watchSeedFallback)Watch(ctx context.Context,ids []string,fn func(Ticker))error{
	for _,id:=range ids{fn(Ticker{Symbol:id,Last:42,Open:40})}
	<-ctx.Done()
	return ctx.Err()
}

func TestMarketWatchMissingSeedFallsBackOnlyThatMember(t *testing.T){
	release:=make(chan struct{})
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		send:=func(sym string,p int){_ = wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","symbol":sym,"data":map[string]any{"lastDone":p,"time":1796825100}})}
		send("700.HK",100)
		select{case <-release:case <-r.Context().Done():return}
		send("9988.HK",200)
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&watchSeedFallback{}}
	got:=make(chan Ticker,8)
	fn:=func(q Ticker){got<-q}
	pool:=newHubWatchReferencePool(ctx,h,fn)
	members:=[]*hubWatchMember{{id:"HKEX:00700",hub:"700.HK"},{id:"HKEX:09988",hub:"9988.HK"}}
	done:=make(chan struct{})
	go func(){h.watchBatch(ctx,members,pool,fn,30*time.Millisecond);close(done)}()
	seenHub,seenMissing:=false,false
	for !seenHub||!seenMissing{
		select{case q:=<-got:
			switch{
			case q.Symbol=="HKEX:00700"&&q.Last==100:seenHub=true
			case q.Symbol=="HKEX:09988"&&q.Last==42:seenMissing=true
			default:t.Fatalf("unexpected fallback %+v",q)
			}
		case <-ctx.Done():t.Fatal("missing seed was not isolated")}
	}
	close(release)
	select{case q:=<-got:if q.Symbol!="HKEX:09988"||q.Last!=200{t.Fatalf("Hub did not retake member %+v",q)}
	case <-ctx.Done():t.Fatal("late Hub seed not consumed")}
	cancel();<-done;pool.workers.Wait()
}

func TestMarketWatchSplitRejectsOnlyBadBatchMember(t *testing.T){
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
		var req struct{Symbols []string `json:"symbols"`}
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		calls.Add(1)
		for _,sym:=range req.Symbols{if sym=="9988.HK"{
			_ = wsjson.Write(r.Context(),c,map[string]any{"type":"error","code":"QUOTE_PERMISSION_DENIED","message":"denied"})
			return
		}}
		_ = wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","symbol":"700.HK","data":map[string]any{"lastDone":100,"time":1796825100}})
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(t.Context(),4*time.Second)
	defer cancel()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&watchSeedFallback{}}
	got:=make(chan Ticker,4);done:=make(chan error,1)
	go func(){done<-h.Watch(ctx,[]string{"HKEX:00700","HKEX:09988"},func(q Ticker){got<-q})}()
	healthy,bad:=false,false
	for !healthy||!bad{
		select{case q:=<-got:
			switch{
			case q.Symbol=="HKEX:00700"&&q.Last==100:healthy=true
			case q.Symbol=="HKEX:09988"&&q.Last==42:bad=true
			default:t.Fatalf("unexpected quote %+v",q)
			}
		case <-ctx.Done():t.Fatal("batch rejection did not isolate security")}
	}
	cancel();<-done
	if calls.Load()!=3{t.Fatalf("expected one split into two sockets, got %d",calls.Load())}
	if split,_:=hubWatchSplit(hubStreamError{code:"UPSTREAM_RATE_LIMITED"});split{t.Fatal("rate limit fans out requests")}
}

func TestMarketWatchReferenceRejectsOldTradingDate(t *testing.T){
	var s hubWatchQuoteState
	now:=time.Date(2026,12,9,10,0,0,0,newYork).Unix()
	q:=hubQuote{Time:now,Last:new(100.0),Session:"Intraday"}
	s.accept("US:AAPL","quote",q,nil)
	q.Time+=86400
	s.accept("US:AAPL","quote",q,nil)
	if _,ok:=s.enrich("2026-12-09",99);ok{t.Fatal("old trading day reference published")}
	if got,ok:=s.enrich("2026-12-10",101);!ok||got.Open!=101||got.ExchangeTime!=q.Time*1000{t.Fatalf("current enrichment %+v %v",got,ok)}
}


func TestMarketWatchReadySocketRetriesBeforeFallback(t *testing.T){
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v1/stream"{w.WriteHeader(http.StatusServiceUnavailable);return}
		c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		n:=calls.Add(1)
		if wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","symbol":"700.HK","data":map[string]any{"symbol":"700.HK","lastDone":100+n,"prevClose":99,"time":1796825100}})!=nil{return}
		if n==1{return} // unexpected transport loss after a valid snapshot
		_,_,_ = c.Read(r.Context())
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client()}
	ctx,cancel:=context.WithTimeout(t.Context(),10*time.Second)
	defer cancel()
	got:=make(chan Ticker,8)
	done:=make(chan error,1)
	go func(){done<-h.Watch(ctx,[]string{"HKEX:00700"},func(q Ticker){select{case got<-q:case <-ctx.Done():}})}()
	defer func(){cancel();<-done}()
	for _,want:=range []float64{101,102}{
		select{
		case q:=<-got:if q.Last!=want{t.Fatalf("quote=%+v want=%v",q,want)}
		case <-ctx.Done():t.Fatalf("ready batch did not reconnect before 30s fallback (calls=%d)",calls.Load())
		}
	}
}
