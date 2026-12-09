package main

import (
	"time"

	"candle/market"
)

// marketQuoteAccepts compares exchange event times where both providers
// expose them. Legacy untimed fallback quotes retain upstream behavior.
func marketQuoteAccepts(current, incoming market.Ticker) bool {
	return incoming.Last > 0 &&
		(current.ExchangeTime == 0 || incoming.ExchangeTime == 0 ||
			incoming.ExchangeTime >= current.ExchangeTime)
}

// applyMarketQuotes is called on the UI thread. Keep the price, extended
// session state and alert input on the same accepted quote revision.
func (a *application) applyMarketQuotes(batch map[string]market.Ticker) {
	now := time.Now()
	for _, t := range batch {
		if !marketQuoteAccepts(a.quotes[t.Symbol], t) {
			continue
		}
		a.quotes[t.Symbol] = t
		if t.ExtKnown {
			if t.Ext != nil {
				a.ext[t.Symbol] = extState{q: *t.Ext, ok: true, asked: now}
			} else {
				a.ext[t.Symbol] = extState{asked: now}
			}
		}
		a.onPrice(t.Symbol, t.Last)
	}
}
