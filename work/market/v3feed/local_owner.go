package v3feed

import (
	"context"
	"errors"
	"sync/atomic"
)

var ErrNativeBuild = errors.New("Native V3 requires the verified SDK build")
var ErrNativeOwnerClosed = errors.New("Native V3 application owner closed")
var ErrNativeHistoryDisabled = errors.New("V3 history is disabled; enable history cache in Data Sources")
var ErrNativeAuthorizationRequired = errors.New("V3 OAuth authorization required")

type LocalOwnerConfig struct {
	DataDir, ClientID, Scope, FactorSource, ProxyURL string
	ExpectedMemberID                                 string
	RetentionAllowed                                 bool
}

// LocalOwner is one application-lifetime owner, not a chart-scoped client.
// Closing permanently disables admission. Repeated Close may finish a
// previous timed-out drain; it never permits a replacement owner.
type LocalOwner struct {
	scope  string
	status func() (string, bool)
	client func(int) (MarketDataClient, error)
	close  func(context.Context) error
	closed atomic.Bool
}

func (o *LocalOwner) Scope() string {
	if o == nil {
		return ""
	}
	return o.scope
}
func (o *LocalOwner) Client(maxBars int) (MarketDataClient, error) {
	if o == nil || o.closed.Load() {
		return nil, ErrNativeOwnerClosed
	}
	if maxBars < 1 || maxBars > 10000 {
		return nil, ErrInvalid
	}
	return o.client(maxBars)
}
func (o *LocalOwner) Close(ctx context.Context) error {
	if o == nil {
		return nil
	}
	if ctx == nil {
		return ErrInvalid
	}
	o.closed.Store(true)
	return o.close(ctx)
}

// UnavailableLocalOwner pins the selected Native route after startup
// failure. A failed owner must never fall through to an external service.
func UnavailableLocalOwner() *LocalOwner {
	return &LocalOwner{client: func(int) (MarketDataClient, error) { return nil, ErrNativeOwnerClosed }, close: func(context.Context) error { return nil }}
}

func (o *LocalOwner) HistoryReady() error {
	if o == nil || o.closed.Load() || o.status == nil {
		return ErrNativeOwnerClosed
	}
	state, history := o.status()
	if state == "auth_required" {
		return ErrNativeAuthorizationRequired
	}
	if state != "ok" {
		return ErrNativeOwnerClosed
	}
	if !history {
		return ErrNativeHistoryDisabled
	}
	return nil
}
