package main

import (
	"context"
	"errors"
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
	if !nativePullGate.last.IsZero() && now.Sub(nativePullGate.last) < nativeQuotePullInterval {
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

var (
	errNativeDesktopETH   = errors.New("Hub V3 Native does not yet provide extended-session chart updates")
	errNativeDesktopStale = errors.New("Hub V3 Native minute cache is stale during the regular session")
)

// Only ordinary desktop Native routes have this fallback policy. An external
// V3 endpoint may have independent all-session snapshots; strict readers
// must not have their requested session rewritten.
func nativeDesktopSessionUnsupported(v v3ChartFeed, sym, iv string) bool {
	interval, ok := market.ParseInterval(iv)
	return v.owner != nil && v.fallback != nil && v.extended && market.IsUSStock(sym) && ok && interval.Intraday()
}

// During the ordinary US regular session, nonempty history is not sufficient
// for a live desktop chart. Inspect the underlying minute rows, not a
// potentially much older aggregate bucket. This is a conservative freshness
// check, not a trading-calendar or completeness assertion.
func nativeDesktopMinuteStale(v v3ChartFeed, sym string, s *v3ChartSession, now time.Time) bool {
	if v.owner == nil || v.fallback == nil || !s.rawMinute || !market.IsUSStock(sym) || v.extended {
		return false
	}
	at := now.In(newYork)
	if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday || market.USSession(now.UnixMilli()) != market.SessionRegular {
		return false
	}
	open := time.Date(at.Year(), at.Month(), at.Day(), 9, 30, 0, 0, newYork)
	const grace = 3 * time.Minute
	if now.Before(open.Add(grace)) {
		return false
	}
	rows := s.prior.Bars
	return len(rows) == 0 || now.UnixMilli()-rows[len(rows)-1].Bar.OpenAt > grace.Milliseconds()
}

// A Yahoo spark daily quote is not an extended-session quote. For the
// displayed fallback intraday chart, a fresh provider bar close is the
// consistent display value, explicitly labelled as such. Do not fabricate
// a previous close, execution quote, or candle from this display value.
func (a *application) fallbackChartDisplay(sym string, now time.Time) (market.Ticker, bool) {
	if a.symbol != sym || a.share == nil || (!a.share.v3Fallback && !a.nativeDesktopChartActive()) || !a.eth() || a.loading || a.err != "" || a.stream != live {
		return market.Ticker{}, false
	}
	bars := a.live()
	if len(bars) == 0 || a.intervalMs() <= 0 || a.streamReceivedAt.IsZero() || now.Sub(a.streamReceivedAt) > 30*time.Second || a.streamReceivedAt.After(now) {
		return market.Ticker{}, false
	}
	b := bars[len(bars)-1]
	if b.T > now.UnixMilli() || now.UnixMilli()-b.T > a.intervalMs()+120000 || b.C <= 0 || math.IsNaN(b.C) || math.IsInf(b.C, 0) {
		return market.Ticker{}, false
	}
	return market.Ticker{Symbol: sym, Last: b.C}, true
}

func (a *application) v3DisplayQuoteLabel(sym string, now time.Time) string {
	if _, ok := a.fallbackChartDisplay(sym, now); ok {
		return a.streamSource + " | latest candle close (not a provider quote)"
	}
	if a.symbol == sym && a.share != nil && a.share.v3Fallback {
		if _, ok := a.fallbackDisplayTicker(sym, now); ok {
			return fallbackSourceLabel(a.v3FallbackQuotes[sym].source) + " | quote snapshot"
		}
		return a.streamSource + " | candle close (not a provider quote)"
	}
	if q, ok := a.currentV3Quote(sym, now); ok {
		return v3QuoteLabel(q)
	}
	if _, ok := a.fallbackDisplayTicker(sym, now); ok {
		return fallbackSourceLabel(a.v3FallbackQuotes[sym].source) + " | quote snapshot"
	}
	return "Hub V3: no recent provider quote"
}


const (
	nativeQuotePullInterval     = 20 * time.Second
	nativeFallbackProbeInterval = 60 * time.Second
)

var errNativeRecovery = errors.New("native provider history recovered")

// Probe before leaving a functioning backup chart. During the US regular
// session a stale 1m response is not sufficient evidence of recovery.
func nativeFallbackReady(ctx context.Context, primary market.Feed, sym, iv string, now time.Time) bool {
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := primary.Klines(call, sym, iv, 0, 4)
	if err != nil || len(rows) == 0 || ctx.Err() != nil {
		return false
	}
	last := rows[len(rows)-1]
	if last.T <= 0 || last.T > now.UnixMilli() || last.C <= 0 || math.IsNaN(last.C) || math.IsInf(last.C, 0) {
		return false
	}
	if market.IsUSStock(sym) && iv == "1m" && market.USSession(now.UnixMilli()) == market.SessionRegular {
		at := now.In(newYork)
		if at.Weekday() >= time.Monday && at.Weekday() <= time.Friday {
			open := time.Date(at.Year(), at.Month(), at.Day(), 9, 30, 0, 0, newYork)
			if now.After(open.Add(3*time.Minute)) && now.UnixMilli()-last.T > 3*60_000 {
				return false
			}
		}
	}
	return true
}
