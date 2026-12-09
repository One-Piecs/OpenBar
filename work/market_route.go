package main

import "candle/market"

// preferredMarketFeed decorates the configured upstream feed, never replaces
// its session or adjustment options. Both quote and chart routing use it.
func (a *application) preferredMarketFeed(sym string, original market.Feed, chart bool) market.Feed {
	if a.set.HubOff || !market.HubSupportsSymbol(sym) {
		return original
	}
	lb := market.NewLongbridgeWithResolver(original, a.hubResolver)
	if chart {
		if market.IsUSStock(sym) {
			lb.Session = "intraday"
			if a.set.StocksETH {
				lb.Session = "all"
			}
		} else if market.IsEastmoney(sym) {
			lb.Adjust = "forward"
			if a.set.Unadjusted {
				lb.Adjust = "none"
			}
		}
	}
	return lb
}
