package main

import (
	"slices"
	"testing"
)

func TestRecoverFeedGapMergesMissingBarsAndPreservesCurrent(t *testing.T) {
	a := testApp()
	a.open("US:SOXS", "1m")
	full := fakeBars(12, 60_000)
	previous, current := full[7].T, full[11].T
	a.bars = slices.Concat(slices.Clone(full[:8]), slices.Clone(full[11:]))
	a.loading, a.stream = false, live
	f := a.share
	f.feed = fakeFeed{bars: full}
	var tasks []func()
	a.spawn = func(fn func()) { tasks = append(tasks, fn) }
	tt := newTester(a, true)
	last := a.bars[len(a.bars)-1]
	a.recoverFeedGap(f, f.feed, "US:SOXS", "1m", previous, current)
	if len(tasks) != 1 {
		t.Fatalf("recovery requests = %d, want 1", len(tasks))
	}
	tasks[0]()
	tt.Frame()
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
	full := fakeBars(8, 60_000)
	a.bars = full[:3]
	f := a.share
	f.feed = fakeFeed{bars: full}
	var tasks []func()
	a.spawn = func(fn func()) { tasks = append(tasks, fn) }
	a.recoverFeedGap(f, f.feed, "US:SOXS", "1m", full[2].T, full[7].T)
	a.open("US:SOXL", "1m")
	tasks[0]()
	if a.symbol != "US:SOXL" || len(a.bars) != 0 {
		t.Fatalf("old recovery changed new chart: %s %+v", a.symbol, a.bars)
	}
}
