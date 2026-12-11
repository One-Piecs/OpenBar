package market

import (
	"context"
	"sync"
)

// ChartEndpointScope binds a logical chart generation to the first accepted
// Hub endpoint. Its credentials and resolver identity are private; never
// serialize it. A zero scope can bind once, and is never rebound.
type ChartEndpointScope struct {
	mu sync.Mutex
	bound bool
	identity hubEndpointIdentity
	resolver *LongbridgeResolver
}

type historyEndpointKey struct{}

// Context attaches the scope to seed, history and subscription operations.
func (s *ChartEndpointScope) Context(ctx context.Context) context.Context {
	if s == nil { return ctx }
	return context.WithValue(ctx, historyEndpointKey{}, s)
}

func withHistoryEndpoint(ctx context.Context) context.Context {
	if _, ok := ctx.Value(historyEndpointKey{}).(*ChartEndpointScope); ok {
		return ctx
	}
	return (&ChartEndpointScope{}).Context(ctx)
}

// Current is an in-memory check only. Nil and unbound scopes preserve the
// existing ordinary-feed/test paths. A retired scope cannot become current
// again when a resolver returns to its former tier.
func (s *ChartEndpointScope) Current() bool {
	if s == nil { return true }
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bound || s.resolver == nil { return true }
	r := s.resolver
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active != nil && hubEndpointScope(*r.active) == s.identity
}

// Same identifies independently seeded chart scopes on the same endpoint.
// Nil/unbound scopes cannot attest cross-chart identity.
func (s *ChartEndpointScope) Same(other *ChartEndpointScope) bool {
	if s == nil || other == nil { return s == other }
	if s == other { return s.Current() }
	s.mu.Lock()
	bound, id, resolver := s.bound, s.identity, s.resolver
	s.mu.Unlock()
	other.mu.Lock()
	same := bound && other.bound && id == other.identity && resolver == other.resolver
	other.mu.Unlock()
	return same && s.Current() && other.Current()
}

func (h Longbridge) verifyHistoryEndpoint(ctx context.Context, ep LongbridgeEndpoint) error {
	s, ok := ctx.Value(historyEndpointKey{}).(*ChartEndpointScope)
	if !ok { return nil }
	s.mu.Lock()
	defer s.mu.Unlock()
	if !h.endpointCurrent(ep) { return errHubResync }
	identity := hubEndpointScope(ep)
	if s.bound && (s.identity != identity || s.resolver != h.Resolver) {
		return errHubResync
	}
	s.bound, s.identity, s.resolver = true, identity, h.Resolver
	return nil
}
