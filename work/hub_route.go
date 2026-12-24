package main

import "candle/market"

// dropHubFeeds stops the shared feeds of the charts the Hub serves, built
// on the route as it was. A chart loading again takes the feed another
// chart already has, those of the tabs not shown too.
func (a *application) dropHubFeeds() {
	seen := map[*sharedFeed]bool{}
	for _, cl := range a.allCells() {
		f := cl.share
		if f == nil || seen[f] || !market.HubSupportsSymbol(cl.symbol) {
			continue
		}
		seen[f] = true
		f.stop()
		if a.feeds[f.key] == f {
			delete(a.feeds, f.key)
		}
	}
}
