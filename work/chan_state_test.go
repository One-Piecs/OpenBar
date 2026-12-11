package main

import (
	"testing"

	"candle/pine"
)

func TestChanStateLazyAllocation(t *testing.T) {
	bars := barsOfCloses(10, 11, 12, 11, 10, 13, 14, 12)
	ma, _ := kindOf("ma")
	chanKind, _ := kindOf(forkChanKind)
	var ordinary series
	ordinary.update(ma, []float64{3}, "close", bars, 1, pine.Env{}, "", nil)
	if ordinary.chanSeriesState != nil {
		t.Fatal("ordinary indicator allocated Chan-only state")
	}
	ordinary.update(ma, []float64{3}, "close", bars, 1, pine.Env{}, "", nil)
	if ordinary.chanSeriesState != nil {
		t.Fatal("ordinary indicator allocated Chan state on cached update")
	}

	var ch series
	ch.update(chanKind, []float64{0}, "close", bars, 1, pine.Env{}, "", nil)
	state := ch.chanSeriesState
	if state == nil || ch.chanInputHash != analysisBarsHash(bars) {
		t.Fatal("Chan did not initialize its own state")
	}
	ch.update(chanKind, []float64{0}, "close", bars, 1, pine.Env{}, "", nil)
	if ch.chanSeriesState != state {
		t.Fatal("cached Chan update replaced state")
	}
	bars[2].H += 1
	ch.update(chanKind, []float64{0}, "close", bars, 1, pine.Env{}, "", nil)
	if ch.chanSeriesState != state || ch.from != 0 || ch.chanInputHash != analysisBarsHash(bars) {
		t.Fatal("history correction did not reuse state and rebuild structure")
	}
}
