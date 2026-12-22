package main

import (
	"testing"

	"candle/market"
)

func TestLoadOlderHandlesSourceEpochMismatch(t *testing.T) {
	t.Run("skips launch while source transition is pending", func(t *testing.T) {
		a := testApp()
		a.bars, a.atStart, a.plotW = fakeBars(100, 60_000), false, 600
		a.share = &sharedFeed{}
		old := a.share.beginMarketSource(market.ChartHub)
		a.cell.marketSource = old
		a.share.beginMarketSource(market.ChartFallback)
		spawned := 0
		a.spawn = func(func()) { spawned++ }
		a.loadOlder()
		if a.older || spawned != 0 {
			t.Fatalf("launched loadOlder across pending source transition: older=%v spawned=%d", a.older, spawned)
		}
	})

	t.Run("clears older when feed epoch changes mid-request without replacing cell epoch", func(t *testing.T) {
		a := testApp()
		bars := fakeBars(100, 60_000)
		a.bars, a.atStart, a.plotW = bars, false, 600
		a.share = &sharedFeed{}
		old := a.share.beginMarketSource(market.ChartHub)
		a.cell.marketSource = old
		a.postModel = func(fn func()) { fn() }
		var job func()
		a.spawn = func(fn func()) { job = fn }
		a.loadOlder()
		if !a.older || job == nil {
			t.Fatalf("expected loadOlder request to start: older=%v job=%v", a.older, job != nil)
		}
		a.share.beginMarketSource(market.ChartFallback)
		job()
		if a.older {
			t.Fatal("stale source epoch callback left a.older stuck true")
		}
		if len(a.bars) != len(bars) {
			t.Fatalf("stale source epoch callback modified bars: got %d want %d", len(a.bars), len(bars))
		}
	})

	t.Run("stale callback does not clear older for newer source request", func(t *testing.T) {
		a := testApp()
		a.bars, a.atStart, a.plotW = fakeBars(100, 60_000), false, 600
		a.share = &sharedFeed{}
		old := a.share.beginMarketSource(market.ChartHub)
		a.cell.marketSource = old
		a.postModel = func(fn func()) { fn() }
		var jobs []func()
		a.spawn = func(fn func()) { jobs = append(jobs, fn) }
		a.loadOlder()
		if !a.older || len(jobs) != 1 {
			t.Fatalf("first request not started: older=%v jobs=%d", a.older, len(jobs))
		}
		next := a.share.beginMarketSource(market.ChartFallback)
		a.cell.marketSource = next
		a.older = false
		a.loadOlder()
		if !a.older || len(jobs) != 2 {
			t.Fatalf("second request not started: older=%v jobs=%d", a.older, len(jobs))
		}
		jobs[0]()
		if !a.older {
			t.Fatal("stale callback cleared a.older owned by newer source request")
		}
	})
}
