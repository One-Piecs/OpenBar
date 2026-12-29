//go:build ios

package main

/*
#cgo LDFLAGS: -framework AuthenticationServices -framework UIKit -framework Foundation
#include <stdlib.h>

void openbar_web_auth(const char *url, const char *scheme);
void openbar_web_auth_cancel(void);
*/
import "C"

import (
	"errors"
	"sync"
	"unsafe"
)

var (
	googleAuthMu       sync.Mutex
	googleAuthCallback func(string, error)
)

func openGoogleAuthSession(authURL, scheme string, done func(string, error)) error {
	if authURL == "" || scheme == "" {
		return errors.New("google auth: missing URL or callback scheme")
	}
	googleAuthMu.Lock()
	googleAuthCallback = done
	googleAuthMu.Unlock()
	cu := C.CString(authURL)
	cs := C.CString(scheme)
	C.openbar_web_auth(cu, cs)
	C.free(unsafe.Pointer(cu))
	C.free(unsafe.Pointer(cs))
	return nil
}

func cancelGoogleAuthSession() {
	googleAuthMu.Lock()
	googleAuthCallback = nil
	googleAuthMu.Unlock()
	C.openbar_web_auth_cancel()
}

//export openbarGoogleAuthDone
func openbarGoogleAuthDone(raw *C.char, errMsg *C.char) {
	var rawURL, errText string
	if raw != nil {
		rawURL = C.GoString(raw)
	}
	if errMsg != nil {
		errText = C.GoString(errMsg)
	}
	googleAuthMu.Lock()
	done := googleAuthCallback
	googleAuthCallback = nil
	googleAuthMu.Unlock()
	if done == nil {
		return
	}
	if errText != "" {
		done("", errors.New(errText))
		return
	}
	done(rawURL, nil)
}

var googleAuthOpen = openGoogleAuthSession
var googleAuthCancel = cancelGoogleAuthSession
