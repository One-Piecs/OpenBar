package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestPinnedHubPermissionWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_PERMISSION_OUT")
	if path==""{t.Skip("cross-repository contract job only")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var fixture map[string]json.RawMessage
	if e=json.Unmarshal(raw,&fixture);e!=nil{t.Fatal(e)}
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Authorization")!="Bearer fixture-permission-wire-token"{t.Error("missing auth")}
		i:=int(calls.Add(1))-1
		keys:=[]string{"startup","auth_required","unknown","refresh","cached","rate_limited"}
		if i>=len(keys){t.Error("extra request");w.WriteHeader(500);return}
		key:=keys[i]
		method,path:="GET","/health?permissions=1"
		if key=="refresh"||key=="rate_limited"{method,path="POST","/v3/permissions/refresh"}
		if r.Method!=method||r.URL.RequestURI()!=path||r.ContentLength!=0{t.Error("unexpected request")}
		if key=="rate_limited"{w.WriteHeader(429)}
		w.Write(fixture[key])
	}))
	defer s.Close()
	c,e:=New(s.URL,"fixture-permission-wire-token",1);if e!=nil{t.Fatal(e)};defer c.Close()
	ctx:=context.Background()
	v,e:=c.Permissions(ctx)
	if e!=nil||v.Permissions.Source!="sdk_raw_profile"||!v.Permissions.PackageValidityAvailable||!v.Permissions.RefreshSupported||len(v.Permissions.Packages)!=2||v.Permissions.Packages[1].Name!="Fixture Z"||v.Permissions.Packages[1].EndAt==""||len(v.Permissions.Markets)!=2||len(v.Permissions.RateLimits)!=1{t.Fatal(v,e)}
	for _,want:=range []string{"auth_required","unknown"}{
		v,e=c.Permissions(ctx);if e!=nil||v.Permissions.State!=want||v.Permissions.ProviderRequestPerformed{t.Fatal(v,e)}
	}
	v,e=c.RefreshPermissions(ctx)
	if e!=nil||!v.Permissions.ProviderRequestPerformed||v.Permissions.MarketDataVerified{t.Fatal(v,e)}
	cached,e:=c.Permissions(ctx)
	if e!=nil||cached.Permissions.ProviderRequestPerformed||cached.Permissions.ObservedAt!=v.Permissions.ObservedAt{t.Fatal(cached,e)}
	if _,e=c.RefreshPermissions(ctx);!errors.Is(e,ErrLimit)||calls.Load()!=6{t.Fatal(e,calls.Load())}
	c.remote=true
	if _,e=c.RefreshPermissions(ctx);e==nil||calls.Load()!=6{t.Fatal("remote refresh admitted")}
}

func TestRefreshPermissionResponseValidation(t *testing.T){
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="POST"||r.URL.Path!="/v3/permissions/refresh"{t.Error("unexpected route")}
		// A cached report cannot masquerade as a successful refresh.
		w.Write([]byte(`{"status":"running","permissions":{"state":"profile_reported","source":"sdk_raw_profile","observed_at":"2026-12-09T00:00:00Z","packages":[],"markets":[],"raw_profile_available":true,"refresh_supported":true,"provider_request_performed":false}}`))
	}))
	defer s.Close()
	c,e:=New(s.URL,"fixture-private-token",1);if e!=nil{t.Fatal(e)};defer c.Close()
	if _,e=c.RefreshPermissions(context.Background());!errors.Is(e,ErrInvalid)||calls.Load()!=1{t.Fatal(e,calls.Load())}
}
