package main

import (
	"strings"

	"candle/market"
)

// reloadHubCharts invalidates the old routing before any chart joins a
// replacement shared feed. Reopening cells one by one can rejoin the old
// feed through another tab, retaining the previous Hub client.
func (a *application) reloadHubCharts() {
	clear(a.v3DisplayQuotes)
	clear(a.ext)
	clear(a.news)
	for sym := range a.quotes { if market.IsUSStock(sym) || market.IsEastmoney(sym) { delete(a.quotes,sym) } }
	if a.waveData != nil {
		a.waveData.invalidateAll()
	}
	isHub := func(c *cell) bool {
		return strings.HasPrefix(c.symbol, "US:") || market.IsEastmoney(c.symbol)
	}
	// Include parked layout cells when detaching, but reopen only charts
	// belonging to each tab's current layout (including background tabs).
	for _, c := range a.allCells() {
		if isHub(c) {
			a.on(c, a.park)
		}
	}
	reopen := func(cells []*cell) {
		for _, c := range cells {
			if isHub(c) {
				a.on(c, func() { a.open(c.symbol, c.interval) })
			}
		}
	}
	reopen(a.cells[:a.shownCells()])
	for i, t := range a.tabs {
		if i != a.set.Tab {
			reopen(t.cells[:min(len(t.cells), layoutCells(t.Layout))])
		}
	}
	a.watchQuotes()
}
