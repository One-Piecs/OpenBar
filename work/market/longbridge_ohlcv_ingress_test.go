package market

import(
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)
func TestHubOHLCVIngressRejectsConflictingRows(t *testing.T){
	good:=`{"time":1796832240,"open":50.21,"high":50.25,"low":50.15,"close":50.15,"volume":1000,"session":"Intraday"}`
	for _,tc:=range []struct{name,rows string;ok bool}{
		{"valid",good,true},{"identical",good+","+good,true},
		{"negative volume",`{"time":1796832240,"open":50.21,"high":50.25,"low":50.15,"close":50.15,"volume":-1,"session":"Intraday"}`,false},
		{"invalid high",`{"time":1796832240,"open":50.21,"high":50.19,"low":50.15,"close":50.15,"volume":1,"session":"Intraday"}`,false},
		{"wrong session",`{"time":1796832240,"open":50.21,"high":50.25,"low":50.15,"close":50.15,"volume":1,"session":"Pre"}`,false},
		{"conflict",good+`,{"time":1796832240,"open":50.21,"high":50.25,"low":50.15,"close":50.16,"volume":1000,"session":"Intraday"}`,false},
	}{
		t.Run(tc.name,func(t *testing.T){
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){fmt.Fprintf(w,`{"fresh":true,"source":"upstream","candles":[%s]}`,tc.rows)}))
			defer srv.Close()
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Session:"intraday",VendorOHLCV:true}
			rows,err:=h.FreshKlines(t.Context(),"US:MUU","1m",5)
			if tc.ok&&(err!=nil||len(rows)!=1||rows[0].C!=50.15){t.Fatalf("rows=%+v err=%v",rows,err)}
			if !tc.ok&&err==nil{t.Fatalf("invalid rows accepted: %+v",rows)}
		})
	}
}
