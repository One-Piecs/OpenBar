package market

import(
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)
func TestMarketHubDiagnosticRetainsCodeNotSecrets(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.WriteHeader(503)
		fmt.Fprint(w,`{"error":{"code":"UPSTREAM_UNAVAILABLE","upstreamCode":301607,"message":"secret-token"}}`)
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Session:"intraday",VendorOHLCV:true}
	_,err:=h.FreshKlines(t.Context(),"US:MUU","1m",5)
	got:=HubDiagnostic(err)
	if got!="HTTP 503 UPSTREAM_UNAVAILABLE (301607)"||strings.Contains(got,"secret"){t.Fatalf("diagnostic=%q",got)}
}
