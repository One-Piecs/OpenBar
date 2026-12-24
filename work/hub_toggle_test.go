package main

import (
	"slices"
	"testing"

	"candle/market"
)

// Confirming the Hub switched on or off reloads every chart it serves on the
// route as it is now. A chart that loads again takes the feed another chart
// already has, so the tabs not shown and the charts beside it must not keep
// the feed built on the route as it was.
func TestHubToggleReloadsEveryChartItServes(t *testing.T) {
	for _, startOff := range []bool{false, true} {
		for _, layout := range []string{"one chart", "two charts", "two tabs"} {
			t.Run(layout, func(t *testing.T) {
				a := yahooApp("US:AAPL", "1m", 60_000)
				a.set.HubOff = startOff
				a.on(a.activeCell(), func() { a.open("US:AAPL", "1m") })
				var coin *cell
				if layout == "two charts" {
					a.setLayout("4")
					a.on(a.cells[1], func() { a.open("US:AAPL", "1m") })
					for _, c := range a.cells[2:] { // the rest start as copies of the first chart
						a.on(c, func() { a.open("BTCUSDT", "1h") })
					}
					coin = a.cells[len(a.cells)-1]
				} else if layout == "two tabs" {
					quickTab(a)
					a.showTab(0)
				}
				key := a.feedKey("US:AAPL", "1m")
				old := a.feeds[key]
				var coinFeed *sharedFeed
				if coin != nil {
					coinFeed = coin.share
				}
				charts := slices.Clone(allCellsShowing(a, "US:AAPL"))
				if old == nil || coin != nil && coinFeed == nil || len(charts) == 0 || layout != "one chart" && len(charts) != 2 {
					t.Fatalf("%s: %d charts, charts' feed %v, coin's %v", layout, len(charts), old != nil, coinFeed != nil)
				}
				a.openSettings()
				a.set.HubOff = !startOff
				a.closeSettings(true)
				if got := a.feeds[key]; got == nil || got == old {
					t.Fatalf("%s: the chart took the feed of the route as it was", layout)
				}
				for _, c := range charts {
					if c.symbol == "US:AAPL" && c.share != a.feeds[key] {
						t.Fatalf("%s: a chart still on the feed %p, want the reloaded feed %p", layout, c.share, a.feeds[key])
					}
				}
				if _, chart := a.barFeedOf("US:AAPL").(market.ChartFeed); chart != startOff {
					t.Fatalf("%s: bar feed is Hub %v, want %v", layout, chart, startOff)
				}
				if coin != nil && coin.share != coinFeed {
					t.Fatal("a chart the Hub does not serve loaded again")
				}
			})
		}
	}
}

func allCellsShowing(a *application, sym string) []*cell {
	var out []*cell
	for _, c := range a.allCells() {
		if c.symbol == sym {
			out = append(out, c)
		}
	}
	return out
}
