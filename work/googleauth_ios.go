//go:build ios

package main

/*
#cgo LDFLAGS: -framework AuthenticationServices -framework UIKit -framework Foundation
#include <stdint.h>
#include <stdlib.h>

void openbar_web_auth(uint64_t sessionID, const char *url, const char *scheme);
void openbar_web_auth_cancel(uint64_t sessionID);
*/
import "C"

import (
	"errors"
	"net/http"
	"sync"
	"unsafe"

	"candle/market"
)

var (
	googleAuthMu       sync.Mutex
	googleAuthID       C.uint64_t
	googleAuthCallback func(string, error)
)

func openGoogleAuthSession(authURL, scheme string, done func(string, error)) error {
	if authURL == "" || scheme == "" {
		return errors.New("google auth: missing URL or callback scheme")
	}
	cu := C.CString(authURL)
	cs := C.CString(scheme)
	googleAuthMu.Lock()
	googleAuthID++
	googleAuthCallback = done
	C.openbar_web_auth(googleAuthID, cu, cs)
	googleAuthMu.Unlock()
	C.free(unsafe.Pointer(cu))
	C.free(unsafe.Pointer(cs))
	return nil
}

func cancelGoogleAuthSession() {
	googleAuthMu.Lock()
	if googleAuthCallback != nil {
		googleAuthCallback = nil
		C.openbar_web_auth_cancel(googleAuthID)
	}
	googleAuthMu.Unlock()
}

//export openbarGoogleAuthDone
func openbarGoogleAuthDone(id C.uint64_t, raw *C.char, failed C.int) {
	googleAuthMu.Lock()
	if id != googleAuthID {
		googleAuthMu.Unlock()
		return
	}
	done := googleAuthCallback
	googleAuthCallback = nil
	googleAuthMu.Unlock()
	if done == nil {
		return
	}
	if failed != 0 {
		done("", errors.New("google auth: browser session failed"))
		return
	}
	done(C.GoString(raw), nil)
}

var googleAuthOpen = openGoogleAuthSession
var googleAuthCancel = cancelGoogleAuthSession

func configureGoogleTransport(client *http.Client) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = market.GoogleProxy
	client.CheckRedirect = blockGoogleRedirect
	client.Transport = googleTransport{
		goHTTP:     transport,
		foundation: googleFoundationTransport{},
		override:   market.HasGoogleProxyOverride,
	}
}
