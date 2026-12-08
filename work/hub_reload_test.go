package main

import (
	"testing"
)

func TestHubReloadReplacesSharedFeedsAcrossTabs(t *testing.T) {
	a := testApp()
	defer a.close()
	defer a.shutdown()
	a.set.HubOff = true // no real provider, testApp suppresses asynchronous work
	a.open("US:AAPL", "1h")
	a.newTab()
	first, second := a.tabs[0].cells[0], a.tabs[1].cells[0]
	old := first.share
	if old == nil || second.share != old || len(old.cells) != 2 {
		t.Fatal("fixture must share a feed across tabs")
	}
	// A third tab with an unrelated market must retain its existing feed.
	a.newTab()
	a.open("BTCUSDT", "1h")
	unrelated := a.activeCell()
	btc := unrelated.share
	// Retain an inactive layout cell; it must not get a subscription merely
	// because the Hub settings change.
	parked := newCell(chartSettings{Symbol: "US:AAPL", Interval: "1d"}, a.set.Chart)
	a.tabs[0].cells = append(a.tabs[0].cells, parked)

	a.reloadHubCharts()
	if first.share == nil || first.share == old || second.share != first.share {
		t.Fatal("old feed reused or replacement not shared")
	}
	if old.ctx.Err() == nil || len(old.cells) != 0 {
		t.Fatal("old feed not fully detached")
	}
	if a.feeds[a.feedKey("US:AAPL", "1h")] != first.share {
		t.Fatal("replacement not registered")
	}
	if unrelated.share != btc || btc.ctx.Err() != nil || a.activeCell() != unrelated {
		t.Fatal("unrelated active chart changed")
	}
	if parked.share != nil {
		t.Fatal("parked chart unexpectedly subscribed")
	}
}
