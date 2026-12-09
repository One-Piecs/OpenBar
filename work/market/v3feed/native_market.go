//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"

	"github.com/One-Piecs/longbridge-hub/v3/native"
)

// Explicit projection keeps internal Hub candle metadata outside the
// stable desktop quote API and avoids structural type-coupling.
func nativeDisplayQuote(q native.Quote) Quote {
	return Quote{
		Symbol: q.Symbol, Last: q.Last, PrevClose: q.PrevClose,
		EventAt: q.EventAt, ReceivedAt: q.ReceivedAt, Session: q.Session,
		Quality: q.Quality, Source: q.Source, SourceSequence: q.SourceSequence,
	}
}

type nativeQuoteReader interface {
	PullQuotes(context.Context, []string) ([]native.Quote, error)
	Subscribe(context.Context, []string, func(context.Context, <-chan native.Event) error) error
}

func (c *NativeClient) FetchQuotes(ctx context.Context, symbols []string) ([]Quote, error) {
	if c == nil || ctx == nil {
		return nil, ErrInvalid
	}
	want, err := quotePullSet(symbols)
	if err != nil {
		return nil, err
	}
	r, ok := c.reader.(nativeQuoteReader)
	if !ok {
		return nil, ErrInvalid
	}
	v, err := r.PullQuotes(ctx, symbols)
	if err != nil {
		return nil, nativeReadError(err)
	}
	if v == nil || len(v) > len(want) {
		return nil, ErrInvalid
	}
	out := make([]Quote, len(v))
	for i, x := range v {
		out[i] = nativeDisplayQuote(x)
	}
	return validateQuotePull(ctx, want, out)
}

// WatchQuotes uses the direct Engine stream, not HTTP/SSE. The existing
// quote-event validator enforces sequence, symbol and timestamp integrity.
// The callback must return promptly; no retry or hidden reconnect is added.
func (c *NativeClient) WatchQuotes(ctx context.Context, symbols []string, fn func(Quote)) error {
	if c == nil || ctx == nil || fn == nil {
		return ErrInvalid
	}
	want, err := quoteStreamSet(symbols)
	if err != nil {
		return err
	}
	r, ok := c.reader.(nativeQuoteReader)
	if !ok {
		return ErrInvalid
	}
	call, cancel := context.WithTimeout(ctx, QuoteSSELifetime)
	defer cancel()
	state := quoteStreamValidator{want: want, prev: map[string]int64{}}
	err = r.Subscribe(call, symbols, func(life context.Context, ch <-chan native.Event) error {
		for {
			select {
			case <-life.Done():
				return life.Err()
			case ev, ok := <-ch:
				if !ok {
					return ErrQuoteStreamEnded
				}
				if err := life.Err(); err != nil {
					return err
				}
				v := quoteEvent{Type: ev.Type, Sequence: ev.Sequence, Quote: nativeDisplayQuote(ev.Quote)}
				if err := state.accept(v); err != nil {
					return err
				}
				fn(v.Quote)
			}
		}
	})
	if err == nil {
		return ErrQuoteStreamEnded
	}
	return nativeReadError(err)
}

type nativePermissionReader interface {
	Permissions(context.Context) (native.PermissionSnapshot, error)
	RefreshPermissions(context.Context) (native.PermissionSnapshot, error)
	ProbePermission(context.Context, string) (native.PermissionProbe, error)
}

func nativePermissionReport(p native.PermissionSnapshot) PermissionReport {
	v := PermissionProfile{State: p.State, Source: p.Source, ObservedAt: p.ObservedAt, QuoteLevel: p.QuoteLevel, SubscribeLimit: p.SubscribeLimit, HistoryCandlestickLimit: p.HistoryCandlestickLimit, RawProfileAvailable: p.RawProfileAvailable, RefreshSupported: p.RefreshSupported, PackageValidityAvailable: p.PackageValidityAvailable, MarketDataVerified: p.MarketDataVerified, ProviderRequestPerformed: p.ProviderRequestPerformed}
	convert := func(in []native.PermissionPackage) []PermissionPackage {
		if in == nil {
			return nil
		}
		out := make([]PermissionPackage, len(in))
		for i, x := range in {
			out[i] = PermissionPackage(x)
		}
		return out
	}
	v.Packages = convert(p.Packages)
	if p.Markets != nil {
		v.Markets = make([]PermissionMarket, len(p.Markets))
		for i, x := range p.Markets {
			v.Markets[i] = PermissionMarket{Key: x.Key, Packages: convert(x.Packages), Warning: x.Warning}
		}
	}
	if p.RateLimits != nil {
		v.RateLimits = make([]PermissionRate, len(p.RateLimits))
		for i, x := range p.RateLimits {
			v.RateLimits[i] = PermissionRate(x)
		}
	}
	status := "running"
	if p.State == "auth_required" {
		status = "auth_required"
	}
	return PermissionReport{Status: status, Permissions: v}
}
func (c *NativeClient) Permissions(ctx context.Context) (PermissionReport, error) {
	if c == nil || ctx == nil {
		return PermissionReport{}, ErrInvalid
	}
	r, ok := c.reader.(nativePermissionReader)
	if !ok {
		return PermissionReport{}, ErrInvalid
	}
	p, err := r.Permissions(ctx)
	if err != nil {
		return PermissionReport{}, nativeReadError(err)
	}
	return validatePermissionReport(nativePermissionReport(p), false)
}
func (c *NativeClient) RefreshPermissions(ctx context.Context) (PermissionReport, error) {
	if c == nil || ctx == nil {
		return PermissionReport{}, ErrInvalid
	}
	r, ok := c.reader.(nativePermissionReader)
	if !ok {
		return PermissionReport{}, ErrInvalid
	}
	p, err := r.RefreshPermissions(ctx)
	if errors.Is(err, native.ErrPermissionRefreshRateLimited) {
		return PermissionReport{}, errors.Join(ErrLimit, err)
	}
	if err != nil {
		return PermissionReport{}, nativeReadError(err)
	}
	return validatePermissionReport(nativePermissionReport(p), true)
}
func (c *NativeClient) ProbePermission(ctx context.Context, symbol string) (PermissionProbeReport, error) {
	if c == nil || ctx == nil || !symbolPattern.MatchString(symbol) {
		return PermissionProbeReport{}, ErrInvalid
	}
	r, ok := c.reader.(nativePermissionReader)
	if !ok {
		return PermissionProbeReport{}, ErrInvalid
	}
	p, err := r.ProbePermission(ctx, symbol)
	if err != nil {
		return PermissionProbeReport{}, nativeReadError(err)
	}
	return validatePermissionProbe(ctx, symbol, PermissionProbeReport(p))
}
