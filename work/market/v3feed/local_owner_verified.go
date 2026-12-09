//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/native"
)

// Startup deadline must not become the Engine lifetime. A separate lifetime
// is canceled only on startup failure or application shutdown.
func OpenLocalOwner(startup context.Context, c LocalOwnerConfig) (*LocalOwner, error) {
	if startup == nil || !syncScopeValid(c.Scope) {
		return nil, ErrInvalid
	}
	if err := startup.Err(); err != nil {
		return nil, err
	}
	var h native.HistoryConfig
	if c.RetentionAllowed {
		h = native.DefaultHistoryConfig(c.Scope)
		h.RetentionAllowed = true
		h.FactorSource = c.FactorSource
	}
	e, err := native.New(native.Config{DataDir: c.DataDir, ClientID: c.ClientID, ExpectedMemberID: c.ExpectedMemberID, ProxyURL: c.ProxyURL, History: h})
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(startup, cancel)
	err = e.Start(life)
	stopped := stop()
	if err != nil || !stopped || startup.Err() != nil {
		cancel()
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		return nil, errors.Join(err, startup.Err(), e.Close(cleanup))
	}
	return &LocalOwner{scope: c.Scope, status: func() (string, bool) {
		s := e.Status()
		return string(s.State), s.HistoryAvailable
	}, client: func(maxBars int) (MarketDataClient, error) {
		return NewNativeClient(e, c.Scope, maxBars)
	}, close: func(ctx context.Context) error { cancel(); return e.Close(ctx) }}, nil
}

func NativeDesktopBuild() bool { return true }

// AuthorizeLocalDesktop never exposes a token. The previous owner must have
// completely drained before the Hub acquires its exclusive provider lock.
func AuthorizeLocalDesktop(ctx context.Context, open func(string)) (string, error) {
	return native.AuthorizeDesktop(ctx, "", open)
}

func ResolveLocalMember(ctx context.Context, id string) (string, error) {
	return native.ResolveDesktopMember(ctx, id, "")
}
