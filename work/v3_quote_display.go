package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// Independent process-local pull budget. Watchlist/tab changes must not
// reset it. This is not a claim about the provider's actual quota.
var v3QuoteBudget struct {
	sync.Mutex
	last time.Time
	used int
}

func reserveV3QuotePull(now time.Time) bool {
	v3QuoteBudget.Lock()
	defer v3QuoteBudget.Unlock()
	if v3QuoteBudget.used >= 30 || (!v3QuoteBudget.last.IsZero() && now.Sub(v3QuoteBudget.last) < time.Minute) {
		return false
	}
	v3QuoteBudget.last = now
	v3QuoteBudget.used++
	return true
}

// Only display provider quotes in watchlist and inactive tab strip. The
// ordinary a.quotes, chart header, alerts, protection and order paths never
// receive them. Unknown/extended session has no regular-close change.
func v3QuoteVisible(q v3feed.Quote, now time.Time) bool {
	return q.EventAt > 0 && q.ReceivedAt >= q.EventAt && q.ReceivedAt <= now.UnixMilli() &&
		now.UnixMilli()-q.ReceivedAt <= 90_000 && now.UnixMilli()-q.EventAt <= 90_000
}

func (a *application) displayQuote(sym string) (market.Ticker, bool) {
	if !a.useV3Hub(sym) {
		q, ok := a.quotes[sym]
		return q, ok
	}
	now := time.Now()
	if a.symbol == sym && a.nativeDesktopChartActive() {
		if q, ok := a.fallbackChartDisplay(sym, now); ok {
			return q, true
		}
	}
	if a.symbol == sym && a.share != nil && a.share.v3Fallback {
		if q, ok := a.fallbackChartDisplay(sym, now); ok {
			return q, true
		}
		return a.fallbackDisplayTicker(sym, now)
	}
	q, ok := a.currentV3Quote(sym, now)
	if !ok {
		return a.fallbackDisplayTicker(sym, time.Now())
	}
	last, _ := strconv.ParseFloat(q.Last, 64)
	var prev float64
	if q.Session == "regular" {
		prev, _ = strconv.ParseFloat(q.PrevClose, 64)
	}
	return market.Ticker{Symbol: sym, Last: last, Open: prev}, true
}

func v3QuoteLabel(q v3feed.Quote) string {
	return "Hub V3 provider quote | " + q.Quality + " | " + q.Session + " | " + time.UnixMilli(q.EventAt).UTC().Format("2006-01-02 15:04:05 UTC")
}

func (a *application) startV3DisplayQuotes(ctx context.Context, list []string) {
	// Explicit owner consent is required because /v3/quote calls the provider.
	native := a.nativeQuoteEnabled()
	if v3QuoteSSEEnabled() && !native {
		return
	}
	if !native && os.Getenv("OPENBAR_V3_ALLOW_QUOTE_PULL") != "1" {
		return
	}
	names := map[string]string{}
	var symbols []string
	for _, sym := range list {
		if !a.useV3Hub(sym) {
			continue
		}
		s, e := v3ChartSymbol(sym)
		if native {
			s, e = nativeDesktopSymbol(sym)
		}
		if e != nil {
			continue
		}
		if _, ok := names[s]; ok {
			continue
		}
		names[s] = sym
		symbols = append(symbols, s)
		if !native && len(symbols) == v3feed.MaxQuoteSymbols {
			break
		}
	}
	if len(symbols) == 0 {
		return
	}
	v := a.chartV3Feed(false)
	a.spawn(func() {
		c, e := v.marketClient(1)
		if e != nil {
			return
		}
		defer c.Close()
		next := 0
		for {
			if ctx.Err() != nil {
				return
			}
			if (native && reserveNativeQuotePull(time.Now())) || (!native && reserveV3QuotePull(time.Now())) {
				batch := symbols[next:min(next+v3feed.MaxQuoteSymbols, len(symbols))]
				quotes, e := c.FetchQuotes(ctx, batch)
				next = (next + len(batch)) % len(symbols)
				a.post(func() {
					if ctx.Err() != nil || a.set.HubV2 || a.set.HubOff {
						return
					}
					dst := make(map[string]v3feed.Quote)
					if e == nil {
						for _, q := range quotes {
							dst[names[q.Symbol]] = q
						}
					}
					if native {
						if a.v3PulledQuotes == nil {
							a.v3PulledQuotes = make(map[string]v3feed.Quote)
						}
						for _, s := range batch {
							sym := names[s]
							if q, ok := dst[sym]; ok {
								a.v3PulledQuotes[sym] = q
							} else if e == nil {
								delete(a.v3PulledQuotes, sym)
							}
						}
					} else {
						a.v3DisplayQuotes = dst
					}
				})
				if e != nil && !native {
					return
				}
			}
			interval := time.Minute
			if native {
				interval = nativeQuotePullInterval
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	})
}

// Only presentation paths call this helper. Raw provider prices must never
// change the legacy execution/alert cache or the adjusted candle values.
func (a *application) chartDisplayPrice() (last, from, chg float64, ok, moved bool) {
	if !a.v3SnapshotChart() && !a.useV3Hub(a.symbol) {
		return a.lastPrice()
	}
	q, has := a.displayQuote(a.symbol)
	if a.nativeDesktopChartActive() && a.share != nil && !a.share.v3Fallback {
		if _, ok := a.currentV3Quote(a.symbol, time.Now()); !ok {
			has = false
		}
	}
	if has {
		if q.Open > 0 {
			return q.Last, q.Open, q.Last/q.Open - 1, true, true
		}
		return q.Last, 0, 0, true, false
	}
	if a.v3SnapshotChart() || a.nativeDesktopChartActive() || (a.share != nil && a.share.v3Fallback) {
		if bars := a.live(); len(bars) > 0 {
			return bars[len(bars)-1].C, 0, 0, true, false
		}
	}
	return 0, 0, 0, false, false
}

func (a *application) chartDisplayPriceLabel() string {
	if a.nativeDesktopChartActive() {
		if _, ok := a.fallbackChartDisplay(a.symbol, time.Now()); ok {
			return a.streamSource + " | latest candle close (not a provider quote)"
		}
	}
	if a.share != nil && a.share.v3Fallback {
		return a.v3DisplayQuoteLabel(a.symbol, time.Now())
	}
	if q, ok := a.currentV3Quote(a.symbol, time.Now()); ok && a.useV3Hub(a.symbol) {
		label := v3QuoteLabel(q)
		p := a.quotePreviewFor(a.symbol)
		if a.v3SnapshotChart() && !a.replay.active && a.interval == "1m" && !a.eth() && a.err == "" && p.Visible(q.Symbol, time.Now()) {
			label += fmt.Sprintf(" | raw quote samples: %g–%g (%d); not candle OHLCV", p.Low, p.High, p.Samples)
		}
		return label
	}
	if a.nativeDesktopChartActive() {
		return a.streamSource + " | latest candle close (not a provider quote)"
	}
	if _, ok := a.fallbackDisplayTicker(a.symbol, time.Now()); ok {
		return fallbackSourceLabel(a.v3FallbackQuotes[a.symbol].source)
	}
	if a.v3SnapshotChart() && v3ChartMinutes(a.interval) > 0 {
		if f, ok := a.share.feed.(v3ChartFeed); ok && f.intradayAdjustment != "forward" {
			return "Hub V3 raw cache close (not a provider quote)"
		}
	}
	return "Hub V3 adjusted cache close (not a provider quote)"
}

func (a *application) quotePreviewFor(sym string) v3feed.QuoteMinutePreview {
	s, e := v3ChartSymbol(sym)
	if e != nil {
		return v3feed.QuoteMinutePreview{}
	}
	if a.v3QuotePreviews != nil {
		return a.v3QuotePreviews[s]
	}
	if a.v3QuotePreview.Symbol == s {
		return a.v3QuotePreview
	}
	return v3feed.QuoteMinutePreview{}
}
