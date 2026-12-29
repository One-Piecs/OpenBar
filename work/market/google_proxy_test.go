package market

import (
	"net/http"
	"net/url"
	"testing"
)

func clearProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(key, "")
	}
}

func TestGoogleProxyUsesSystemRouteByDefault(t *testing.T) {
	clearProxyEnvironment(t)
	previous := appProxy.Swap(nil)
	t.Cleanup(func() { SetProxy(previous) })
	if HasGoogleProxyOverride() {
		t.Fatal("default network route must use the native iOS transport")
	}
}

func TestGoogleProxyPreservesExplicitOpenBarProxy(t *testing.T) {
	clearProxyEnvironment(t)
	explicit := &url.URL{Scheme: "http", Host: "127.0.0.1:8902"}
	previous := appProxy.Swap(explicit)
	t.Cleanup(func() { SetProxy(previous) })
	req, err := http.NewRequest(http.MethodPost, "https://oauth2.googleapis.com/token", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !HasGoogleProxyOverride() {
		t.Fatal("explicit proxy must use the Go proxy transport")
	}
	proxy, err := GoogleProxy(req)
	if err != nil || proxy != explicit {
		t.Fatalf("resolved proxy=%v, err=%v", proxy, err)
	}
}
