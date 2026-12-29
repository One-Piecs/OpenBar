package main

import (
	"errors"
	"io"
	"log"
	"net/url"
	"strings"

	"candle/lang"
)

func (l *googleLogin) trace(stage string) {
	if l.native {
		log.Printf("openbar: Google sign-in %s", stage)
	}
}

func (l *googleLogin) takeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	want, err := url.Parse(l.redirect)
	if err != nil || !strings.EqualFold(u.Scheme, want.Scheme) || u.Host != want.Host ||
		u.Path != want.Path || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	return err == nil && l.take(query)
}

func (a *application) googleNativeResult(l *googleLogin, raw string, authErr error) {
	if a.syncer.login != l || l.received.Load() {
		return
	}
	switch {
	case authErr != nil:
		l.trace("browser session failed")
		a.syncer.googleErr = lang.T("无法打开谷歌登录，请重试")
	case raw == "":
		l.trace("browser session canceled")
		a.syncer.googleErr = lang.T("你取消了授权")
	case l.takeURL(raw):
		return
	default:
		l.trace("rejected native callback")
		a.syncer.googleErr = lang.T("谷歌登录回调无效，请重试")
	}
	a.cancelGoogle()
}

func googleResponseInterrupted(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
