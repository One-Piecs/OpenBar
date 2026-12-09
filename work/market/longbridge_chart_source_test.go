package market

import(
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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
