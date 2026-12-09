package main

import (
	"context"
	"math"
	"os"
	"sync"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// Same backup route as V2; never start a second Hub to degrade V3.
func (a *application) v3FallbackFeed(sym string) market.Feed {
	if market.IsUSStock(sym) {
		y := a.yahoo
		y.RTH, y.ETH = a.set.FuturesRTH, a.set.StocksETH
		return y
	}
	if market.IsEastmoney(sym) {
		return a.east
	}
	return nil
}

func fallbackSourceLabel(source string) string {
	return source + " (Hub V3 fallback)"
}

type fallbackDisplayQuote struct {
	ticker   market.Ticker
	source   string
	received time.Time
}

func (a *application) fallbackDisplayTicker(sym string, now time.Time) (market.Ticker, bool) {
	q, ok := a.v3FallbackQuotes[sym]
	if !ok || q.received.After(now) || now.Sub(q.received) > 2*time.Minute {
		return market.Ticker{}, false
	}
	return q.ticker, true
}

func (a *application) nativeQuoteEnabled() bool {
	return a.v3NativeOwner != nil && v3NativeDesktopSelected(a.set, a.v3LocalChild, os.Getenv("OPENBAR_V3_HUB_URL"))
}

var nativePullGate struct {
	sync.Mutex
	last time.Time
}

func reserveNativeQuotePull(now time.Time) bool {
	nativePullGate.Lock()
	defer nativePullGate.Unlock()
	if !nativePullGate.last.IsZero() && now.Sub(nativePullGate.last) < time.Minute {
		return false
	}
	nativePullGate.last = now
	return true
}

// Independently owned caches prevent stream teardown from erasing the
// watchlist pull, and an old pull cannot overwrite a newer stream event.
func (a *application) currentV3Quote(sym string, now time.Time) (v3feed.Quote, bool) {
	stream, sok := a.v3DisplayQuotes[sym]
	pull, pok := a.v3PulledQuotes[sym]
	sok = sok && v3QuoteVisible(stream, now)
	pok = pok && v3QuoteVisible(pull, now)
	if pok && (!sok || pull.EventAt > stream.EventAt) {
		return pull, true
	}
	return stream, sok
}

// Display-only backup, never placed in the execution/alert price cache.
func (a *application) followV3FallbackDisplay(ctx context.Context, feed market.Feed, symbols []string) {
	source := market.FeedSource(feed)
	pause := time.Second
	for ctx.Err() == nil {
		_ = feed.Watch(ctx, symbols, func(q market.Ticker) {
			if q.Last <= 0 || math.IsNaN(q.Last) || math.IsInf(q.Last, 0) {
				return
			}
			now := time.Now()
			a.post(func() {
				if ctx.Err() != nil || !a.useV3Hub(q.Symbol) {
					return
				}
				if a.v3FallbackQuotes == nil {
					a.v3FallbackQuotes = make(map[string]fallbackDisplayQuote)
				}
				a.v3FallbackQuotes[q.Symbol] = fallbackDisplayQuote{ticker: q, source: source, received: now}
			})
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 30*time.Second)
	}
}
