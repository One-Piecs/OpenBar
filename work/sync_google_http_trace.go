package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

const (
	googleDNSStarted uint32 = 1 << iota
	googleDNSOK
	googleDNSFailed
	googleConnectStarted
	googleConnectOK
	googleConnectFailed
	googleTLSStarted
	googleTLSOK
	googleTLSFailed
	googleConnObtained
	googleConnReused
	googleRequestWritten
	googleRequestWriteFailed
	googleResponseStarted
)

type googleTokenTraceKey struct{}

type googleTokenHTTPTrace struct {
	stages     atomic.Uint32
	foundation atomic.Bool
}

func (t *googleTokenHTTPTrace) context(ctx context.Context) context.Context {
	finish := func(err error, ok, failed uint32) {
		if err == nil {
			t.stages.Or(ok)
		} else {
			t.stages.Or(failed)
		}
	}
	return httptrace.WithClientTrace(context.WithValue(ctx, googleTokenTraceKey{}, t), &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { t.stages.Or(googleDNSStarted) },
		DNSDone:  func(info httptrace.DNSDoneInfo) { finish(info.Err, googleDNSOK, googleDNSFailed) },
		ConnectStart: func(_, _ string) {
			t.stages.Or(googleConnectStarted)
		},
		ConnectDone: func(_, _ string, err error) {
			finish(err, googleConnectOK, googleConnectFailed)
		},
		TLSHandshakeStart: func() { t.stages.Or(googleTLSStarted) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			finish(err, googleTLSOK, googleTLSFailed)
		},
		GotConn: func(info httptrace.GotConnInfo) {
			stage := googleConnObtained
			if info.Reused {
				stage |= googleConnReused
			}
			t.stages.Or(stage)
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			finish(info.Err, googleRequestWritten, googleRequestWriteFailed)
		},
		GotFirstResponseByte: func() { t.stages.Or(googleResponseStarted) },
	})
}

func googleHTTPStage(stages, started, ok, failed uint32) string {
	switch {
	case stages&ok != 0 && stages&failed != 0:
		return "ok+failed"
	case stages&ok != 0:
		return "ok"
	case stages&failed != 0:
		return "failed"
	case started != 0 && stages&started != 0:
		return "started"
	default:
		return "none"
	}
}

func (t *googleTokenHTTPTrace) summary() string {
	stages := t.stages.Load()
	conn := "none"
	if stages&googleConnReused != 0 {
		conn = "reused"
	} else if stages&googleConnObtained != 0 {
		conn = "new"
	}
	transport := "go"
	if t.foundation.Load() {
		transport = "foundation"
	}
	return fmt.Sprintf("token HTTP transport=%s dns=%s connect=%s tls=%s conn=%s write=%s response_started=%t",
		transport, googleHTTPStage(stages, googleDNSStarted, googleDNSOK, googleDNSFailed),
		googleHTTPStage(stages, googleConnectStarted, googleConnectOK, googleConnectFailed),
		googleHTTPStage(stages, googleTLSStarted, googleTLSOK, googleTLSFailed),
		conn, googleHTTPStage(stages, 0, googleRequestWritten, googleRequestWriteFailed),
		stages&googleResponseStarted != 0)
}

func (l *googleLogin) exchangeCode(g *googleDrive, v url.Values, settingsFile string) (access, refresh, scope string, life time.Duration, err error) {
	ctx := context.Background()
	if l.native {
		var trace googleTokenHTTPTrace
		ctx = trace.context(ctx)
		defer func() {
			summary := trace.summary()
			l.trace(summary)
			if settingsFile == "" {
				return
			}
			dir := filepath.Join(filepath.Dir(settingsFile), "logs")
			if os.MkdirAll(dir, 0o700) != nil ||
				writeAtomic(filepath.Join(dir, "google-token-http.txt"), []byte(summary+"\n"), 0o600) != nil {
				l.trace("token HTTP diagnostic could not be saved")
			}
		}()
	}
	return g.tokenRequest(ctx, v)
}
