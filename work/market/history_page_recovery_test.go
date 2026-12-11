package market

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMarketWaveDailyRecoverySamePage(t *testing.T) {
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.URL.Path!="/v1/kline"||r.URL.Query().Get("count")!="5"||r.URL.Query().Get("adjust")!="none"{t.Errorf("changed page: %s",r.URL.String())}
		if calls.Load()==1{w.WriteHeader(502);fmt.Fprint(w,`{"error":{"code":"UPSTREAM_EMPTY_RESPONSE","message":"secret"}}`);return}
		fmt.Fprint(w,`{"candles":[{"time":1796101200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`)
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Adjust:"none"}
	p:=PinnedHistory{ChartFeed:h,Source:ChartHub,Endpoint:&ChartEndpointScope{}}
	bars,err:=p.Klines(WithHistoryPageRecovery(t.Context()),"US:SOXS","1d",0,5)
	if err!=nil||len(bars)!=1||calls.Load()!=2{t.Fatalf("bars=%v err=%v calls=%d",bars,err,calls.Load())}
}

func TestMarketWaveDailyPageFailureDiagnostic(t *testing.T) {
	for _,tc:=range []struct{code string;status,upstream,wantCalls int}{
		{"UPSTREAM_ERROR",502,123,1},{"INVALID_VENDOR_CANDLES",502,0,1},
		{"HISTORY_QUOTA_EXCEEDED",503,301607,1},{"",502,0,2},
	}{
		t.Run(tc.code,func(t *testing.T){
			var calls atomic.Int32
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls.Add(1)
				if r.URL.Path!="/v1/kline/history"{t.Errorf("wrong page: %s",r.URL.Path)}
				w.WriteHeader(tc.status)
				fmt.Fprintf(w,`{"error":{"code":%q,"upstreamCode":%d,"message":"secret"}}`,tc.code,tc.upstream)
			}))
			defer srv.Close()
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Adjust:"none"}
			p:=PinnedHistory{ChartFeed:h,Source:ChartHub,Endpoint:&ChartEndpointScope{}}
			_,err:=p.Klines(WithHistoryPageRecovery(t.Context()),"US:SOXS","1d",1796000000000,5)
			got:=HistoryDiagnostic(err)
			if int(calls.Load())!=tc.wantCalls||!strings.Contains(got,fmt.Sprintf("history count=6 cursor=1796000000000 retry=%d",tc.wantCalls-1))||strings.Contains(got,"secret"){t.Fatalf("calls=%d diagnostic=%q",calls.Load(),got)}
		})
	}
}
