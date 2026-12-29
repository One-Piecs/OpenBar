package market

import (
	"cmp"
	"net/http"
	"net/url"
	"os"
)

func googleProxyEnvironmentConfigured() bool {
	return cmp.Or(os.Getenv("HTTPS_PROXY"), os.Getenv("https_proxy"), os.Getenv("HTTP_PROXY"), os.Getenv("http_proxy")) != ""
}

// HasGoogleProxyOverride reports whether Google networking should use the Go proxy transport.
func HasGoogleProxyOverride() bool {
	return appProxy.Load() != nil || googleProxyEnvironmentConfigured()
}

// GoogleProxy uses OpenBar's explicit proxy first, then an environment override.
func GoogleProxy(req *http.Request) (*url.URL, error) {
	if appProxy.Load() != nil {
		return Proxy(req)
	}
	return http.ProxyFromEnvironment(req)
}
