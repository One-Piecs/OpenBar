package main

import (
	"errors"
	"net/http"
)

type googleTransport struct {
	goHTTP     http.RoundTripper
	foundation http.RoundTripper
	override   func() bool
}

func (t googleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if u.Scheme != "https" || u.User != nil || u.Opaque != "" ||
		(u.Host != "oauth2.googleapis.com" && u.Host != "www.googleapis.com") {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("Google: invalid API destination")
	}
	if t.override() {
		return t.goHTTP.RoundTrip(req)
	}
	return t.foundation.RoundTrip(req)
}

func blockGoogleRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}
