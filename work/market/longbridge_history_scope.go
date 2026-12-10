package market

import (
	"context"
	"sync"
)

// One logical historical read (including recursive grouping and anchored
// recovery) must never combine rows from different resolver generations.
// The first successful page can still use the ordinary tier failover.
type historyEndpointKey struct{}

type historyEndpointScope struct {
	mu sync.Mutex
	bound bool
	identity hubEndpointIdentity
}

func withHistoryEndpoint(ctx context.Context) context.Context {
	if _, ok := ctx.Value(historyEndpointKey{}).(*historyEndpointScope); ok {
		return ctx
	}
	return context.WithValue(ctx, historyEndpointKey{}, &historyEndpointScope{})
}

func (h Longbridge) verifyHistoryEndpoint(ctx context.Context, ep LongbridgeEndpoint) error {
	s, ok := ctx.Value(historyEndpointKey{}).(*historyEndpointScope)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !h.endpointCurrent(ep) {
		return errHubResync
	}
	identity := hubEndpointScope(ep)
	if s.bound && s.identity != identity {
		return errHubResync
	}
	s.bound, s.identity = true, identity
	return nil
}
