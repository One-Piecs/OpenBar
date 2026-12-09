package main

import (
	"context"
	"os"
	"sort"
	"strings"

	"candle/market/v3feed"
)

// Only accessed by the GUI thread. The identity includes the actual
// route, credential and renewal policy, not the legacy watchlist contents.
// Do not log this key. A finished watch remains owned until the route
// changes, so unrelated watchlist edits cannot reset exhausted budgets.
type quoteWatchKey struct {
	owner               *v3feed.LocalOwner
	symbol, base, token string
	lanCA, lanToken     string
	renew, multi        bool
}
type quoteWatchOwner struct {
	key    quoteWatchKey
	cancel context.CancelFunc
}

func (o *quoteWatchOwner) stop() {
	if o.cancel != nil {
		o.cancel()
	}
	*o = quoteWatchOwner{}
}
func (o *quoteWatchOwner) reconcile(key quoteWatchKey) (context.Context, bool) {
	if key.symbol == "" {
		o.stop()
		return nil, false
	}
	if o.cancel != nil && o.key == key {
		return nil, false
	}
	o.stop()
	ctx, cancel := context.WithCancel(context.Background())
	o.key, o.cancel = key, cancel
	return ctx, true
}
func (a *application) stopQuoteWatch() {
	a.v3QuoteWatch.stop()
	clear(a.v3DisplayQuotes)
	clear(a.v3PulledQuotes)
	a.v3QuotePreview = v3feed.QuoteMinutePreview{}
	clear(a.v3QuotePreviews)
}
func multiQuoteEnabled() bool { return os.Getenv("OPENBAR_V3_ALLOW_MULTI_QUOTE_SSE") == "1" }

// Active symbol gets priority when the visible layout exceeds the cap.
// Sort the admitted set for identity: focus/reorder within the set is
// not a new subscription. No watchlist/alert or inactive-tab expansion.
func (a *application) quoteWatchSymbols(multi bool) []string {
	if len(a.cells) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(sym string) {
		if len(out) >= v3feed.MaxQuoteStreamSymbols || !a.useV3Hub(sym) {
			return
		}
		s, e := v3ChartSymbol(sym)
		if a.nativeQuoteEnabled() {
			s, e = nativeDesktopSymbol(sym)
		}
		if e != nil || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, sym)
	}
	add(a.activeCell().symbol)
	if multi {
		visible := a.cells[:min(len(a.cells), layoutCells(a.set.Layout))]
		present := map[string]bool{}
		for _, c := range visible {
			present[c.symbol] = true
		}
		// Preserve the still-visible admitted set before filling vacancies.
		// In a layout with >4 unique symbols this avoids churn when focus
		// moves among symbols already admitted to the current owner.
		if a.v3QuoteWatch.key.multi {
			for _, sym := range strings.Split(a.v3QuoteWatch.key.symbol, ",") {
				if present[sym] {
					add(sym)
				}
			}
		}
		for _, c := range visible {
			add(c.symbol)
		}
	}
	sort.Strings(out)
	return out
}
func (a *application) syncQuoteWatch() {
	multi := multiQuoteEnabled() || a.nativeQuoteEnabled()
	if !v3QuoteSSEEnabled() && !a.nativeQuoteEnabled() {
		a.stopQuoteWatch()
		return
	}
	ss := a.quoteWatchSymbols(multi)
	if len(ss) == 0 {
		a.stopQuoteWatch()
		return
	}
	v := a.chartV3Feed(false)
	key := quoteWatchKey{owner: v.owner, symbol: strings.Join(ss, ","), base: v.base, token: v.token, lanCA: v.lanCA, lanToken: v.lanToken, renew: liveRenewalEnabled() || a.nativeQuoteEnabled(), multi: multi}
	ctx, changed := a.v3QuoteWatch.reconcile(key)
	if !changed {
		return
	}
	clear(a.v3DisplayQuotes)
	clear(a.v3QuotePreviews)
	a.v3QuotePreview = v3feed.QuoteMinutePreview{}
	a.startV3QuoteSSE(ctx, key, ss)
}
