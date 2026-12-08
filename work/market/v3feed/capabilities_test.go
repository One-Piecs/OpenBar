package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func capabilityFixture() map[string]any {
	return map[string]any{
		"contract":"lbh.capabilities.v1","api_major":3,"channel":"alpha","mode":"live",
		"persistence":true,"schema_version":6,"minute_max_days":31,"native_max_days":730,"history_basis":"date-v1","revision_protocol":"lbh.revisions.v1",
		"routes":[]string{"quote","quote_sse","cache_history","pinned_snapshot","revision_poll","revision_ws"},
		"v2_drop_in":false,"provider_permissions_verified":false,"coverage_certified":false,
		"confirmed_bars_certified":false,"production_ready":false,"automatic_fallback":false,
	}
}

func TestDeploymentCapabilities(t *testing.T) {
	for _, tc:=range []struct{
		name string; change func(map[string]any); code int; probeOK, chartOK bool
	}{
		{"raw only",nil,200,true,false},
		{"factor route",func(m map[string]any){m["routes"]=append(m["routes"].([]string),"registered_factors")},200,true,true},
		{"legacy",nil,404,false,false},
		{"auth",nil,401,false,false},
		{"missing false claim",func(m map[string]any){delete(m,"v2_drop_in")},200,false,false},
		{"missing daily limit",func(m map[string]any){delete(m,"native_max_days")},200,false,false},
		{"wrong daily limit",func(m map[string]any){m["native_max_days"]=31},200,false,false},
		{"wrong schema",func(m map[string]any){m["schema_version"]=5},200,false,false},
		{"fallback",func(m map[string]any){m["automatic_fallback"]=true},200,false,false},
		{"duplicate route",func(m map[string]any){m["routes"]=append(m["routes"].([]string),"quote")},200,false,false},
		{"wrong protocol",func(m map[string]any){m["revision_protocol"]="other"},200,false,false},
		{"nonpersistent",func(m map[string]any){m["persistence"]=false;m["schema_version"]=0;m["minute_max_days"]=0;m["native_max_days"]=0;m["history_basis"]="";m["revision_protocol"]="";m["routes"]=[]string{"quote","quote_sse","provider_kline"}},200,true,false},
	} {
		t.Run(tc.name,func(t *testing.T){
			m:=capabilityFixture()
			if tc.change!=nil {tc.change(m)}
			calls:=0
			s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls++
				if r.URL.Path!="/v3/deployment-capabilities" || r.Method!="GET" || r.Header.Get("Authorization")!="Bearer synthetic-token-123" {t.Error("unexpected request")}
				w.WriteHeader(tc.code)
				_ = json.NewEncoder(w).Encode(m)
			}))
			defer s.Close()
			c,e:=New(s.URL,"synthetic-token-123",100);if e!=nil{t.Fatal(e)};defer c.Close()
			v,e:=c.ProbeCapabilities(context.Background())
			if (e==nil)!=tc.probeOK || e!=nil&&!errors.Is(e,ErrCapabilities){t.Fatal(e)}
			if e==nil {
				for _,ws:=range []bool{false,true}{
					if (v.RequireChartCapabilities(ws)==nil)!=tc.chartOK {t.Fatal("wrong chart decision")}
				}
			}
			if calls!=1{t.Fatal("unexpected retry or fallback")}
		})
	}
}
