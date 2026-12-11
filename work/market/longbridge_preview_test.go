package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestMarketHubPricePreviewContract(t *testing.T) {
	p := hubPricePreview{Symbol:"AAPL.US",Period:"1m",Session:"Pre",BarTime:1000,EventTime:1020,Price:103,HasTradeActivity:true}
	got,ok:=p.forChart("AAPL.US","1m","all",1021_000)
	if !ok || got.T!=1000_000 || got.At!=1020_000 || got.Price!=103 { t.Fatalf("preview=%+v ok=%v",got,ok) }
	for _,tc:=range []struct{symbol,interval,session string;now int64}{
		{"AAPL.US","1m","intraday",1021_000},
		{"MSFT.US","1m","all",1021_000},
		{"AAPL.US","5m","all",1021_000},
		{"AAPL.US","1m","all",1200_000},
	} {
		if _,ok:=p.forChart(tc.symbol,tc.interval,tc.session,tc.now);ok {t.Fatalf("accepted wrong/stale preview: %+v",tc)}
	}
}

func TestMarketHubManagedPreviewStopsCompatibilityBridge(t *testing.T) {
	prevNow, prevStart := hubNow,hubOvernightStartDelay
	t.Cleanup(func(){hubNow,hubOvernightStartDelay=prevNow,prevStart})
	at:=time.Date(2026,12,9,8,5,20,0,newYork)
	hubNow=func() time.Time{return at}
	hubOvernightStartDelay=500*time.Millisecond
	var quoteSubscriptions,barCalls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v1/stream" { w.WriteHeader(503);return }
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		if req["action"]!="subscribe_candlesticks" {quoteSubscriptions.Add(1);return}
		frames:=[]map[string]any{
			{"type":"capabilities","protocol":"reliable-v1","sequenceScope":"connection","features":[]string{"candle_price_preview"}},
			{"type":"candlesticks_snapshot","watermark":"2","candlesticks":[]any{}},
			{"type":"candle_price_preview","preview":map[string]any{"symbol":"AAPL.US","period":"1m","session":"Pre","barTime":at.Truncate(time.Minute).Unix(),"eventTime":at.Unix(),"price":103,"hasTradeActivity":true}},
		}
		for i, frame:=range frames {
			frame["connectionId"],frame["streamEpoch"],frame["sequence"]="c","e",string(rune('1'+i))
			if wsjson.Write(r.Context(),c,frame)!=nil{return}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"all"}
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	got:=make(chan CandlePricePreview,1)
	done:=make(chan error,1)
	go func(){done<-h.hubStream(ctx,"US:AAPL","1m",func(Bar,bool,int64){barCalls.Add(1)},func(p CandlePricePreview){
		if p.At!=0 { select { case got<-p:default: } }
	})}()
	defer func(){cancel();<-done}()
	select {
	case p:=<-got:
		if p.Price!=103 {t.Fatalf("preview=%+v",p)}
	case <-ctx.Done(): t.Fatal("negotiated preview not delivered")
	}
	select {case <-ctx.Done():t.Fatal("stream stopped");case <-time.After(650*time.Millisecond):}
	if quoteSubscriptions.Load()!=0 || barCalls.Load()!=0 {
		t.Fatalf("preview duplicated legacy bridge or mutated bars: subscriptions=%d bars=%d",quoteSubscriptions.Load(),barCalls.Load())
	}
}

func TestMarketHubAuditHintTriggersRecoveryWithoutBarOrDisconnect(t *testing.T) {
	at:=time.Now()
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		frames:=[]map[string]any{
			{"type":"capabilities","protocol":"reliable-v1","sequenceScope":"connection","features":[]string{"candle_reconcile_hint"}},
			{"type":"ack","action":"subscribe_candlesticks"},
			{"type":"candle_reconcile_needed","symbol":"MSFT.US","period":"1m","reason":"closed_bar_mismatch","from":at.Unix()-120,"to":at.Unix()-120},
			{"type":"candle_reconcile_needed","symbol":"AAPL.US","period":"1m","reason":"closed_bar_mismatch","from":at.Unix()-120,"to":at.Unix()-120},
		}
		for i, frame:=range frames {
			frame["connectionId"],frame["streamEpoch"],frame["sequence"]="c","e",string(rune('1'+i))
			if wsjson.Write(r.Context(),c,frame)!=nil{return}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"intraday"}
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	var bars atomic.Int32
	var repairs atomic.Int32
	got:=make(chan struct{},1)
	done:=make(chan error,1)
	go func(){done<-h.hubStreamWithRecovery(ctx,"US:AAPL","1m",func(Bar,bool,int64){bars.Add(1)},func(){
		repairs.Add(1)
		select {case got<-struct{}{}:default:}
	})}()
	defer func(){cancel();<-done}()
	select {
	case <-got:
	case <-ctx.Done():t.Fatal("no matching repair hint")
	}
	if repairs.Load()!=1 || bars.Load()!=0 {
		t.Fatalf("repairs=%d bars=%d",repairs.Load(),bars.Load())
	}
	select {
	case err:=<-done:
		done<-err
		t.Fatalf("repair hint disconnected stream: %v",err)
	default:
	}
}

func TestMarketSubscriptionAckIsNotADataTimeout(t *testing.T) {
	req:=map[string]any{"action":"subscribe_candlesticks"}
	for _,tc:=range []struct{typ,action string;want bool}{
		{"ack","subscribe_candlesticks",true},
		{"ack","subscribe",false},
		{"error","subscribe_candlesticks",false},
		{"welcome","subscribe_candlesticks",false},
	}{
		if got:=hubSubscriptionAcknowledged(req,hubWireEnvelope{Type:tc.typ,Action:tc.action});got!=tc.want {
			t.Fatalf("ack %+v: got %v",tc,got)
		}
	}
}

func TestMarketAmbiguousFrameMarksIntegrityBeforeBar(t *testing.T){
	at:=time.Now().Truncate(time.Minute)
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		// Legacy endpoint: no separate integrity notice or capabilities.
		_ = wsjson.Write(r.Context(),c,map[string]any{
			"type":"candlestick","isConfirmed":true,
			"candlestick":map[string]any{"time":at.Unix(),"open":100,"high":102,"low":99,"close":101,"volume":10,"session":"Intraday","ambiguous":true},
		})
		<-r.Context().Done()
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"intraday"}
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	noted,delivered:=false,false
	_ = h.hubStreamEvents(ctx,"US:AAPL","1m",func(b Bar,closed bool,_ int64){
		if !noted||closed{t.Errorf("ambiguous row published without prior integrity: noted=%v closed=%v",noted,closed)}
		delivered=true
		cancel()
	},nil,nil,func(n CandleIntegrityNotice){
		if len(n.Times)!=1||n.Times[0]!=at.UnixMilli()||n.Unknown{t.Errorf("notice=%+v",n)}
		noted=true
	})
	if !noted||!delivered{t.Fatal("ambiguous frame was not displayed with protection")}
}
func TestMarketAmbiguousHistoryCannotVerifyGap(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		_,_=w.Write([]byte(`{"fresh":true,"source":"upstream","candles":[{"time":1796227200,"open":10,"high":12,"low":9,"close":11,"volume":3,"ambiguous":true}]}`))
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Session:"intraday"}
	if rows,err:=h.FreshKlines(t.Context(),"US:AAPL","1m",10);err==nil||len(rows)!=0{t.Fatalf("ambiguous history accepted: %+v %v",rows,err)}
}
