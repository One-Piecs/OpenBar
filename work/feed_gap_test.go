package main

import (
	"slices"
	"testing"
	"time"

	"candle/market"
)

// Use a fixed regular US session instead of depending on CI wall time.
func gapFixtureBars(n int) []market.Bar {
	bars := fakeBars(n, 60_000)
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, newYork).UnixMilli()
	for i := range bars {
		bars[i].T = start + int64(i)*60_000
	}
	return bars
}

func TestRecoverFeedGapMergesMissingBarsAndPreservesCurrent(t *testing.T) {
	a := testApp()
	a.open("US:SOXS", "1m")
	full := gapFixtureBars(12)
	previous, current := full[7].T, full[11].T
	a.bars = slices.Concat(slices.Clone(full[:8]), slices.Clone(full[11:]))
	a.loading, a.stream = false, live
	f := a.share
	f.feed = fakeFeed{bars: full}
	var tasks, posts []func()
	a.spawn = func(fn func()) { tasks = append(tasks, fn) }
	a.post = func(fn func()) { posts = append(posts, fn) }
	last := a.bars[len(a.bars)-1]
	a.recoverFeedGap(f, f.feed, "US:SOXS", "1m", previous, current)
	if len(tasks) != 1 {
		t.Fatalf("recovery requests = %d, want 1", len(tasks))
	}
	tasks[0]()
	// The worker has returned and canceled its request context. A successful
	// response must still apply on the UI thread while the parent feed is live.
	if len(posts) != 1 || !f.recovering {
		t.Fatalf("queued recovery: posts=%d recovering=%t", len(posts), f.recovering)
	}
	posts[0]()
	if f.recovering {
		t.Fatal("recovery not released")
	}
	if len(a.bars) != len(full) {
		t.Fatalf("bars after recovery = %d, want %d", len(a.bars), len(full))
	}
	if got := a.bars[len(a.bars)-1]; got != last {
		t.Fatalf("current live bar replaced: got %+v, want %+v", got, last)
	}
}

func TestRecoverFeedGapDropsResultAfterChartSwitch(t *testing.T) {
	a := testApp()
	a.open("US:SOXS", "1m")
	full := gapFixtureBars(8)
	a.bars = full[:3]
	f := a.share
	f.feed = fakeFeed{bars: full}
	var tasks []func()
	a.spawn = func(fn func()) { tasks = append(tasks, fn) }
	a.recoverFeedGap(f, f.feed, "US:SOXS", "1m", full[2].T, full[7].T)
	if len(tasks) != 1 {
		t.Fatalf("recovery requests = %d, want 1", len(tasks))
	}
	a.open("US:SOXL", "1m")
	tasks[0]()
	if a.symbol != "US:SOXL" || len(a.bars) != 0 {
		t.Fatalf("old recovery changed new chart: %s %+v", a.symbol, a.bars)
	}
}
