package market

import(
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

func TestMarketChartSourcePinnedHistory(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(503)}))
	defer srv.Close()
	fallback:=&hubFallback{}
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:"all"}
	rows,source,err:=h.ChartSeed(t.Context(),"US:AAPL","1m")
	if err!=nil || source!=ChartFallback || len(rows)!=1 || fallback.calls.Load()!=1{t.Fatalf("seed=%+v source=%v err=%v",rows,source,err)}
	if _,err:=h.ChartKlinesAt(t.Context(),"US:AAPL","1m",1000,10,ChartHub);err==nil || fallback.calls.Load()!=1{t.Fatal("pinned Hub history silently fell back")}
	if _,err:=h.ChartKlinesAt(t.Context(),"US:AAPL","1m",1000,10,ChartFallback);err!=nil || fallback.calls.Load()!=2{t.Fatal("pinned fallback history failed")}
}

type sourceTestFallback struct{hubFallback}
func(f *sourceTestFallback)Stream(ctx context.Context,_ string,_ string,fn func(Bar,bool,int64))error{
	fn(Bar{T:1000,O:42,H:42,L:42,C:42},false,1000)
	return ctx.Err()
}

func TestMarketChartSwitchRequiresSeedBeforeFallbackBar(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w,"unavailable")
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&sourceTestFallback{},Session:"intraday"}
	ctx,cancel:=context.WithCancel(t.Context())
	defer cancel()
	switched,emitted:=false,false
	_ = h.StreamChart(ctx,"US:AAPL","1m",ChartHub,ChartStreamHooks{
		Switch:func(s ChartSource,rows []Bar){
			if s!=ChartFallback || len(rows)!=1{t.Fatalf("switch=%v rows=%+v",s,rows)}
			switched=true
		},
		Bar:func(s ChartSource,b Bar,_ bool,_ int64){
			if !switched || s!=ChartFallback || b.C!=42{t.Fatalf("unseeded stream %v %+v",s,b)}
			emitted=true
			cancel()
		},
	})
	if !switched||!emitted{t.Fatal("fallback not delivered")}
}

func TestMarketYahooSecondarySeedIsPinned(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(503)}))
	defer srv.Close()
	backup:=&sourceTestBackup{}
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:Yahoo{Base:srv.URL,HTTP:srv.Client(),Backup:backup},Session:"all"}
	rows,source,err:=h.ChartSeed(t.Context(),"US:AAPL","1m")
	if err!=nil||source!=ChartSecondary||len(rows)!=1||backup.calls.Load()!=1{t.Fatalf("seed=%+v source=%v err=%v calls=%d",rows,source,err,backup.calls.Load())}
	if _,err:=h.ChartKlinesAt(t.Context(),"US:AAPL","1m",0,10,ChartFallback);err==nil||backup.calls.Load()!=1{t.Fatal("Yahoo pin silently called secondary")}
	if _,err:=h.ChartKlinesAt(t.Context(),"US:AAPL","1m",0,10,ChartSecondary);err!=nil||backup.calls.Load()!=2{t.Fatal("secondary pin failed")}
}
type sourceTestBackup struct{hubFallback}
func(*sourceTestBackup)Has(string)bool{return true}
func(*sourceTestBackup)Search(context.Context,string)([]Instrument,error){return nil,nil}

func TestMarketEastmoneyStrictChartDisablesTencent(t *testing.T){
	e:=Eastmoney{}
	if bars,_:=e.tencent();bars==""{t.Fatal("default Tencent missing")}
	e.chartNoTencent=true
	if bars,prices:=e.tencent();bars!=""||prices!=""{t.Fatal("strict primary source still uses Tencent")}
}

type failedSeedFallback struct{hubFallback; empty bool}
func(f *failedSeedFallback)Klines(context.Context,string,string,int64,int)([]Bar,error){
	if f.empty{return nil,nil}
	return nil,fmt.Errorf("fallback history unavailable")
}
func(f *failedSeedFallback)Stream(ctx context.Context,_ string,_ string,fn func(Bar,bool,int64))error{
	fn(Bar{T:1000,O:42,H:42,L:42,C:42},false,1000)
	return ctx.Err()
}
func TestMarketChartFailedOrEmptySeedDoesNotSwitch(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(503)}))
	defer srv.Close()
	for _,empty:=range []bool{false,true}{
		h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&failedSeedFallback{empty:empty},Session:"intraday"}
		err:=h.StreamChart(t.Context(),"US:AAPL","1m",ChartHub,ChartStreamHooks{
			Switch:func(ChartSource,[]Bar){t.Error("failed seed switched provider")},
			Bar:func(ChartSource,Bar,bool,int64){t.Error("unseeded bar published")},
		})
		if err==nil{t.Fatal("failed seed reported success")}
	}
}

func TestMarketChartAcknowledgedWithoutCanonicalBar(t *testing.T){
	for _,kind:=range []string{"ack","candlesticks_snapshot"}{
		t.Run(kind,func(t *testing.T){
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
				var req map[string]any
				if wsjson.Read(r.Context(),c,&req)!=nil{return}
				frames:=[]map[string]any{
					{"type":"capabilities","protocol":"reliable-v1","sequenceScope":"connection"},
					{"type":"ack","action":"subscribe"}, // unrelated ACK
					{"type":kind,"action":"subscribe_candlesticks","watermark":"3","candlesticks":[]any{}},
				}
				for i,frame:=range frames{
					frame["connectionId"],frame["streamEpoch"],frame["sequence"]="c","e",fmt.Sprint(i+1)
					if wsjson.Write(r.Context(),c,frame)!=nil{return}
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"intraday"}
			ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
			defer cancel()
			var states []bool
			_ = h.StreamChart(ctx,"US:AAPL","1m",ChartHub,ChartStreamHooks{
				Bar:func(ChartSource,Bar,bool,int64){t.Error("ACK/snapshot fabricated a bar")},
				Switch:func(ChartSource,[]Bar){t.Error("quiet subscription switched provider")},
				Connection:func(source ChartSource,ready bool){
					if source!=ChartHub{t.Error("wrong source")}
					states=append(states,ready)
					if ready{cancel()}
				},
			})
			if len(states)!=2||!states[0]||states[1]{t.Fatalf("connection states %v",states)}
		})
	}
}

func TestMarketVendorChartSeedRequiresFreshUpstream(t *testing.T){
	for _,fresh:=range []bool{false,true}{
		t.Run(fmt.Sprint(fresh),func(t *testing.T){
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Query().Get("fresh")!="1"||r.URL.Query().Get("adjust")!="none"||r.URL.Query().Get("session")!="intraday"{t.Errorf("wrong vendor query: %s",r.URL.RawQuery)}
				source:="cache";if fresh{source="upstream"}
				fmt.Fprintf(w,`{"fresh":%t,"source":%q,"candles":[{"time":1796828640,"open":13.535,"high":13.566,"low":13.530,"close":13.565,"volume":26200,"session":"Intraday"}]}`,fresh,source)
			}))
			defer srv.Close()
			fallback:=&hubFallback{}
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:"intraday",VendorOHLCV:true}
			if !h.UseVendorOHLCV("US:MUU","1m")||h.UseVendorOHLCV("US:MUU","1d"){t.Fatal("native policy scope")}
			rows,source,err:=h.ChartSeed(t.Context(),"US:MUU","1m")
			if err!=nil||len(rows)!=1{t.Fatalf("seed=%+v err=%v",rows,err)}
			if fresh&&(source!=ChartHub||rows[0].C!=13.565||fallback.calls.Load()!=0){t.Fatalf("vendor row altered: %+v source=%v",rows,source)}
			if !fresh&&(source!=ChartFallback||fallback.calls.Load()!=1){t.Fatal("cache accepted as fresh")}
		})
	}
}

func TestMarketVendorChartStreamOnlyHints(t *testing.T){
	for _,session:=range []string{"intraday","all"}{
		t.Run(session,func(t *testing.T){
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path!="/v1/stream"{t.Errorf("unexpected legacy HTTP pull: %s",r.URL.Path);w.WriteHeader(503);return}
				c,err:=websocket.Accept(w,r,nil);if err!=nil{return};defer c.CloseNow()
				var req map[string]any
				if wsjson.Read(r.Context(),c,&req)!=nil{return}
				if req["session"]!=session{t.Errorf("session=%v",req)}
				frames:=[]map[string]any{
					{"type":"capabilities","protocol":"reliable-v1","sequenceScope":"connection"},
					{"type":"candlesticks_snapshot","watermark":"2","candlesticks":[]any{}},
					{"type":"candlestick","symbol":"MUU.US","period":"1m","candlestick":map[string]any{"time":1796828640,"open":13.53,"high":13.57,"low":13.52,"close":13.54,"volume":100,"session":"Intraday"}},
				}
				for i,frame:=range frames{
					frame["connectionId"],frame["streamEpoch"],frame["sequence"]="c","e",fmt.Sprint(i+1)
					if wsjson.Write(r.Context(),c,frame)!=nil{return}
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:session,VendorOHLCV:true}
			ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second);defer cancel()
			hints,forming:=0,0
			_ = h.StreamChart(ctx,"US:MUU","1m",ChartHub,ChartStreamHooks{
				Activity:func(){hints++;cancel()},
				Forming:func(b Bar,_ int64){
					if b.T==0{return}
					forming++
					if b.C!=13.54{t.Errorf("wrong forming bar: %+v",b)}
				},
				Bar:func(ChartSource,Bar,bool,int64){t.Error("local aggregate wrote vendor chart")},
				Switch:func(ChartSource,[]Bar){t.Error("unexpected provider switch")},
				Correction:func([]Bar){t.Error("aggregate correction wrote vendor chart")},
				Integrity:func(CandleIntegrityNotice){t.Error("aggregate uncertainty poisoned vendor chart")},
			})
			if hints!=1||forming!=1{t.Fatalf("activity=%d forming=%d",hints,forming)}
		})
	}
}

func TestMarketVendorSeedRetriesSmallPageBeforeFallback(t *testing.T){
	for _,session:=range []string{"intraday","all"}{
		t.Run(session,func(t *testing.T){
			var counts []string
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				q:=r.URL.Query()
				if q.Get("session")!=session||q.Get("fresh")!="1"{t.Errorf("wrong request: %s",r.URL.RawQuery)}
				counts=append(counts,q.Get("count"))
				if q.Get("count")=="1000"{w.WriteHeader(503);return}
				fmt.Fprint(w,`{"fresh":true,"source":"upstream","candles":[{"time":1796828640,"open":13.535,"high":13.566,"low":13.530,"close":13.565,"volume":26200,"session":"Intraday"}]}`)
			}))
			defer srv.Close()
			fallback:=&hubFallback{}
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:session,VendorOHLCV:true}
			rows,source,verified,err:=h.ChartSeedWithStatus(t.Context(),"US:MUU","1m")
			if err!=nil||source!=ChartHub||!verified||len(rows)!=1||fallback.calls.Load()!=0{t.Fatalf("seed=%+v source=%v verified=%v err=%v",rows,source,verified,err)}
			if fmt.Sprint(counts)!="[1000 200]"{t.Fatalf("requests=%v",counts)}
		})
	}
}
func TestMarketVendorSeedKeepsHubCacheExplicitlyPending(t *testing.T){
	for _,available:=range []bool{true,false}{
		t.Run(fmt.Sprint(available),func(t *testing.T){
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Query().Get("fresh")=="1"||!available{w.WriteHeader(429);return}
				fmt.Fprint(w,`{"fresh":false,"source":"cache","candles":[{"time":1796828640,"open":13.535,"high":13.566,"low":13.530,"close":13.565,"volume":26200,"session":"Intraday"}]}`)
			}))
			defer srv.Close()
			fallback:=&hubFallback{}
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:"intraday",VendorOHLCV:true}
			rows,source,verified,err:=h.ChartSeedWithStatus(t.Context(),"US:MUU","1m")
			if err!=nil||len(rows)!=1{t.Fatalf("seed=%+v err=%v",rows,err)}
			if available&&(source!=ChartHub||verified||fallback.calls.Load()!=0){t.Fatal("available Hub cache caused fallback or claimed verification")}
			if !available&&(source!=ChartFallback||fallback.calls.Load()!=1){t.Fatal("unavailable Hub did not fall back")}
		})
	}
}
func TestMarketVendorSocketFailureWithAvailableHubDoesNotSwitch(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/stream"||r.URL.Query().Get("fresh")=="1"{w.WriteHeader(503);return}
		fmt.Fprint(w,`{"fresh":false,"source":"cache","candles":[{"time":1796828640,"open":13.535,"high":13.566,"low":13.530,"close":13.565,"volume":26200,"session":"Intraday"}]}`)
	}))
	defer srv.Close()
	fallback:=&hubFallback{}
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:"intraday",VendorOHLCV:true}
	err:=h.StreamChart(t.Context(),"US:MUU","1m",ChartHub,ChartStreamHooks{
		Bar:func(ChartSource,Bar,bool,int64){t.Error("cached probe published a bar")},
		SwitchSeed:func(ChartSource,[]Bar,bool){t.Error("scoped failure switched provider")},
	})
	if err!=errHubResync||fallback.calls.Load()!=0{t.Fatalf("err=%v fallback=%d",err,fallback.calls.Load())}
}

func TestMarketVendorRawNativeScope(t *testing.T){
	for _,symbol:=range []string{"US:MUU","HKEX:00700","SSE:600519","SZSE:000001"}{
		h:=Longbridge{Adjust:"none",Session:"intraday"}
		if !h.UseVendorOHLCV(symbol,"1m")||h.UseVendorOHLCV(symbol,"1d"){t.Fatalf("raw scope %s",symbol)}
		h.Adjust="forward"
		if h.UseVendorOHLCV(symbol,"1m"){t.Fatalf("adjusted scope %s",symbol)}
	}
}

func TestMarketChartRetiredEndpointRequiresReplacementSeed(t *testing.T){
	server:=func(close float64)*httptest.Server{
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			if r.URL.Path!="/v1/kline"{t.Errorf("unexpected request before replacement: %s",r.URL.Path);w.WriteHeader(503);return}
			fmt.Fprintf(w,`{"fresh":true,"source":"upstream","candles":[{"time":1796828640,"open":10,"high":30,"low":9,"close":%g,"volume":100,"session":"Intraday"}]}`,close)
		}))
	}
	first,next:=server(11),server(22)
	defer first.Close();defer next.Close()
	ep1:=LongbridgeEndpoint{Base:first.URL,Source:LongbridgeSourceLocal,generation:1}
	ep2:=LongbridgeEndpoint{Base:next.URL,Source:LongbridgeSourceManual,generation:2}
	r:=&LongbridgeResolver{active:&ep1,checkedAt:time.Now(),probeTTL:time.Hour,generation:1}
	h:=Longbridge{Resolver:r,Session:"intraday",VendorOHLCV:true}
	scope:=&ChartEndpointScope{}
	rows,source,verified,err:=h.ChartSeedWithStatus(scope.Context(t.Context()),"US:AAPL","1m")
	if err!=nil||source!=ChartHub||!verified||len(rows)!=1||rows[0].C!=11||!scope.Current(){t.Fatalf("initial seed: %v %v %v %v",rows,source,verified,err)}
	r.mu.Lock();r.active=&ep2;r.generation=2;r.checkedAt=time.Now();r.mu.Unlock()
	if rows,err:=h.FreshKlines(scope.Context(t.Context()),"US:AAPL","1m",2);err==nil||len(rows)!=0{t.Fatal("retired chart accepted replacement history without reseed")}
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second);defer cancel()
	switched:=false
	_ = h.StreamChart(ctx,"US:AAPL","1m",ChartHub,ChartStreamHooks{
		Endpoint:scope,
		Bar:func(ChartSource,Bar,bool,int64){t.Error("bar published before replacement")},
		SwitchEpoch:func(s ChartSource,bars []Bar,verified bool,endpoint *ChartEndpointScope){
			if s!=ChartHub||!verified||len(bars)!=1||bars[0].C!=22||endpoint==scope||!endpoint.Current()||scope.Current(){t.Errorf("invalid replacement seed: %v %v %v",s,bars,verified)}
			switched=true;cancel()
		},
	})
	if !switched{t.Fatal("same-provider endpoint change did not reseed")}
}


func TestMarketFallbackPromotionRequiresVerifiedHubSeed(t *testing.T){
	var freshReady atomic.Bool
	var cacheReads atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Query().Get("fresh")=="1"{
			if !freshReady.Load(){w.WriteHeader(429);return}
			fmt.Fprint(w,`{"fresh":true,"source":"upstream","candles":[{"time":1796828640,"open":34,"high":36,"low":33,"close":34.91,"volume":100,"session":"Intraday"}]}`)
			return
		}
		cacheReads.Add(1)
		fmt.Fprint(w,`{"fresh":false,"source":"cache","candles":[{"time":1796828640,"open":34,"high":36,"low":33,"close":34.91,"volume":100,"session":"Intraday"}]}`)
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"all",VendorOHLCV:true}
	for i:=0;i<3;i++{
		rows,source,verified,err:=h.chartSeedWithCachePolicy(t.Context(),"US:SOXL","1m",[]ChartSource{ChartHub},false)
		if err==nil||len(rows)!=0||source!=0||verified{t.Fatal("unverified Hub promoted from fallback")}
	}
	if cacheReads.Load()!=0{t.Fatal("fallback promotion consumed a cached seed")}
	freshReady.Store(true)
	rows,source,verified,err:=h.chartSeedWithCachePolicy(t.Context(),"US:SOXL","1m",[]ChartSource{ChartHub},false)
	if err!=nil||source!=ChartHub||!verified||len(rows)!=1||rows[0].C!=34.91{t.Fatal("verified Hub did not recover",err)}
}

func TestMarketDailySeedRecoversVendorRejectedPageOnly(t *testing.T){
	for _,tc:=range []struct{name,period,code string;status int;fresh bool;reject500 bool;want string;source ChartSource}{
		{"daily","1d","INVALID_VENDOR_CANDLES",502,true,false,"[1000 500]",ChartHub},
		{"daily200","1d","INVALID_VENDOR_CANDLES",502,true,true,"[1000 500 200]",ChartHub},
		{"unverified","1d","INVALID_VENDOR_CANDLES",502,false,false,"[1000 500]",ChartFallback},
		{"ordinary503","1d","UPSTREAM_ERROR",503,true,false,"[1000]",ChartFallback},
		{"weekly","1w","INVALID_VENDOR_CANDLES",502,true,false,"[1000 500]",ChartHub},
		{"monthly","1M","INVALID_VENDOR_CANDLES",502,true,false,"[1000 500]",ChartHub},
	}{
		t.Run(tc.name,func(t *testing.T){
			for _,withStatus:=range []bool{false,true}{
				var counts []string
				srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
					q:=r.URL.Query();count:=q.Get("count")
					counts=append(counts,count)
					if q.Get("period")!=tc.period||q.Get("adjust")!="forward"||q.Get("session")!=""{t.Errorf("unexpected basis: %s",q.Encode())}
					if count=="1000"||tc.reject500&&count=="500"{
						w.WriteHeader(tc.status);fmt.Fprintf(w,`{"error":{"code":%q}}`,tc.code);return
					}
					if q.Get("fresh")!="1"{t.Error("short seed not fresh")}
					source:="cache";if tc.fresh{source="upstream"}
					fmt.Fprintf(w,`{"fresh":%t,"source":%q,"candles":[{"time":1796101200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`,tc.fresh,source)
				}))
				fallback:=&hubFallback{}
				h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Session:"all"}
				ctx:=(&ChartEndpointScope{}).Context(t.Context())
				var rows []Bar;var source ChartSource;var err error
				if withStatus{var verified bool;rows,source,verified,err=h.ChartSeedWithStatus(ctx,"US:SOXS",tc.period);if !verified{t.Error("seed not verified")}}else{rows,source,err=h.ChartSeed(ctx,"US:SOXS",tc.period)}
				if err!=nil||source!=tc.source||len(rows)!=1||fmt.Sprint(counts)!=tc.want{t.Fatalf("rows=%v source=%v err=%v counts=%v",rows,source,err,counts)}
				if source==ChartHub&&(fallback.calls.Load()!=0||rows[0].C!=11){t.Fatal("vendor seed altered or fallback invoked")}
				counts=nil
				if _,err:=h.ChartKlinesAt(ctx,"US:SOXS",tc.period,0,1000,ChartHub);err==nil||fmt.Sprint(counts)!="[1000]"{t.Fatal("pinned history silently shortened")}
				srv.Close()
			}
		})
	}
}

func TestMarketDailyFallbackPromotionUsesVerifiedShortSeed(t *testing.T){
	var calls []string
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		count:=r.URL.Query().Get("count");calls=append(calls,count)
		if count=="1000"{w.WriteHeader(502);fmt.Fprint(w,`{"error":{"code":"INVALID_VENDOR_CANDLES"}}`);return}
		fmt.Fprint(w,`{"fresh":true,"source":"upstream","candles":[{"time":1796101200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`)
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{}}
	rows,source,verified,err:=h.chartSeedWithCachePolicy(t.Context(),"US:SOXS","1d",[]ChartSource{ChartHub},false)
	if err!=nil||source!=ChartHub||!verified||len(rows)!=1||fmt.Sprint(calls)!="[1000 500]"{t.Fatalf("promotion: rows=%v source=%v verified=%v err=%v calls=%v",rows,source,verified,err,calls)}
}

func TestMarketAdjustedNativeSeedRecoveryAllPeriods(t *testing.T){
	for _,period:=range hubPeriods{
		t.Run(period,func(t *testing.T){
			var counts []string
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				q:=r.URL.Query();counts=append(counts,q.Get("count"))
				if q.Get("adjust")!="forward"||q.Get("period")!=period{t.Errorf("changed basis: %s",q.Encode())}
				if q.Get("count")=="1000"{w.WriteHeader(502);fmt.Fprint(w,`{"error":{"code":"INVALID_VENDOR_CANDLES"}}`);return}
				if q.Get("fresh")!="1"{t.Error("not a fresh seed")}
				fmt.Fprint(w,`{"fresh":true,"source":"upstream","candles":[{"time":1796101200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`)
			}))
			defer srv.Close()
			fallback:=&hubFallback{}
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Adjust:"forward",Session:"all"}
			rows,source,verified,err:=h.ChartSeedWithStatus(t.Context(),"US:SOXS",period)
			if err!=nil||source!=ChartHub||!verified||len(rows)!=1||fallback.calls.Load()!=0||fmt.Sprint(counts)!="[1000 500]"{t.Fatalf("seed: %v %v %v %v %v",rows,source,verified,err,counts)}
		})
	}
}
func TestMarketGroupedSeedRecoveryBoundsBasePage(t *testing.T){
	for _,tc:=range []struct{period,base string;unit byte;step,n int}{
		{"3M","1M",'M',1,9},{"12M","1M",'M',1,36},{"2w","1w",'w',7,8},{"2d","1d",'d',1,8},{"6m","1m",'m',1,30},
	}{
		t.Run(tc.period,func(t *testing.T){
			var counts []string
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				q:=r.URL.Query();counts=append(counts,q.Get("count"))
				if q.Get("period")!=tc.base||q.Get("adjust")!="forward"{t.Errorf("changed base: %s",q.Encode())}
				if q.Get("count")=="1000"{w.WriteHeader(502);fmt.Fprint(w,`{"error":{"code":"INVALID_VENDOR_CANDLES"}}`);return}
				if q.Get("count")!="500"||q.Get("fresh")!="1"||r.URL.Path!="/v1/kline"{t.Errorf("unexpected recovery page: %s",r.URL.String())}
				fmt.Fprint(w,`{"fresh":true,"source":"upstream","candles":[`)
				start:=time.Date(2024,1,1,9,30,0,0,newYork)
				if tc.unit=='d'{start=time.Date(2026,12,1,9,30,0,0,newYork)}
				if tc.unit=='m'{start=time.Date(2026,12,1,9,30,0,0,newYork)}
				for j,at:=0,start;j<tc.n;j++{
					if j>0{fmt.Fprint(w,",")}
					fmt.Fprintf(w,`{"time":%d,"open":10,"high":12,"low":9,"close":11,"volume":3}`,at.Unix())
					switch tc.unit{
					case 'M':at=at.AddDate(0,1,0)
					case 'w':at=at.AddDate(0,0,tc.step)
					case 'd':at=at.AddDate(0,0,1);for at.Weekday()==time.Saturday||at.Weekday()==time.Sunday{at=at.AddDate(0,0,1)}
					default:at=at.Add(time.Duration(tc.step)*time.Minute)
					}
				}
				fmt.Fprint(w,"]}")
			}))
			defer srv.Close()
			fallback:=&hubFallback{}
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:fallback,Adjust:"forward",Session:"all"}
			rows,source,verified,err:=h.ChartSeedWithStatus(t.Context(),"US:SOXS",tc.period)
			if err!=nil||source!=ChartHub||!verified||len(rows)==0||fallback.calls.Load()!=0||fmt.Sprint(counts)!="[1000 500]"{t.Fatalf("grouped seed: rows=%v source=%v verified=%v err=%v calls=%v",rows,source,verified,err,counts)}
		})
	}
}
func TestMarketShortCalendarSeedDoesNotBridgeMissingMonth(t *testing.T){
	g,_:=calendarGrouping("3M",newYork)
	raw:=[]Bar{}
	for _,month:=range []time.Month{1,2,4,5,6,7,8,9}{
		raw=append(raw,Bar{T:time.Date(2026,month,1,9,30,0,0,newYork).UnixMilli(),O:10,H:12,L:9,C:11,V:1})
	}
	suffix:=shortSeedCalendarSuffix(raw,g)
	if len(suffix)!=6||suffix[0]!=raw[2]{t.Fatalf("bad suffix: %v",suffix)}
	out:=discardShortSeedFirstBucket(g.group(suffix))
	if len(out)!=1||out[0].V!=3{t.Fatalf("incomplete group or gap bridged: %v",out)}
}

func TestMarketVendorSnapshotPublishesOnlyCurrentForming(t *testing.T) {
	oldNow := hubNow
	at := time.Date(2026, 12, 9, 10, 5, 20, 0, newYork)
	hubNow = func() time.Time { return at }
	t.Cleanup(func(){ hubNow = oldNow })
	for _, current := range []bool{false, true} {
		t.Run(fmt.Sprint(current), func(t *testing.T) {
			bucket := at.Truncate(time.Minute).Unix()
			if !current { bucket -= 60 }
			row := func(ts int64, price float64) map[string]any {
				return map[string]any{"time":ts,"open":price,"high":price,"low":price,"close":price,"volume":100,"session":"Intraday"}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/stream" { t.Error("unexpected HTTP recovery"); w.WriteHeader(503); return }
				c, err := websocket.Accept(w,r,nil); if err != nil { return }; defer c.CloseNow()
				var req map[string]any
				if wsjson.Read(r.Context(),c,&req) != nil { return }
				frames := []map[string]any{
					{"type":"capabilities","protocol":"reliable-v1","sequenceScope":"connection"},
					{"type":"candlesticks_snapshot","watermark":"2","candlesticks":[]any{row(bucket-60,13.5),row(bucket,13.6)}},
				}
				for i, frame := range frames {
					frame["connectionId"],frame["streamEpoch"],frame["sequence"]="c","e",fmt.Sprint(i+1)
					if wsjson.Write(r.Context(),c,frame)!=nil { return }
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			h := Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&hubFallback{},Session:"intraday",VendorOHLCV:true}
			ctx,cancel := context.WithTimeout(t.Context(),3*time.Second); defer cancel()
			var frames []Bar
			hints:=0
			_ = h.StreamChart(ctx,"US:MUU","1m",ChartHub,ChartStreamHooks{
				FormingOrdered:func(b Bar,_ int64,o CandleStreamOrder){
					if b.T==0 { return }
					if !o.Valid() { t.Error("snapshot lost reliable order") }
					frames=append(frames,b)
				},
				Activity:func(){ hints++; if hints==2 { cancel() } },
				Bar:func(ChartSource,Bar,bool,int64){ t.Error("snapshot modified canonical vendor rows") },
				Switch:func(ChartSource,[]Bar){ t.Error("unexpected provider switch") },
			})
			if hints!=2 { t.Fatalf("activity=%d",hints) }
			if current {
				if len(frames)!=1 || frames[0].T!=bucket*1000 || frames[0].C!=13.6 { t.Fatalf("current snapshot not projected: %+v",frames) }
			} else if len(frames)!=0 { t.Fatalf("closed snapshot projected: %+v",frames) }
		})
	}
}
