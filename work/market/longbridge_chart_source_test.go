package market

import(
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
