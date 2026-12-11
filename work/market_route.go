package main

import (
	"context"

	"candle/market"
)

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

// marketHistoryPage pins pagination to the applied provider generation.
// For ordinary feeds and unseeded primary charts, keep the original path.
func marketHistoryPage(ctx context.Context, feed market.Feed, symbol, interval string, end int64, limit int, epoch *marketSourceEpoch) ([]market.Bar, error) {
	if chart, ok := feed.(market.ChartFeed); ok && epoch != nil {
		chart = chart.WithChartVendorOHLCV(epoch.vendorOHLCV)
		return chart.ChartKlinesAt(epoch.endpoint.Context(ctx), symbol, interval, end, limit, epoch.source)
	}
	return feed.Klines(ctx, symbol, interval, end, limit)
}
