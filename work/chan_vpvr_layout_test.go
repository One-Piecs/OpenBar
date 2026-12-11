package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChanVPVRAvoidance(t *testing.T) {
	a := withIndicators(forkChanKind, "vpvr")
	a.chanShowPlan = true
	s := a.seriesFor(&a.indicators[0])
	s.planReady = true
	s.plans[0] = chanPlan{Long: true, Status: "waiting", EntryLow: 100, EntryHigh: 101, Trigger: 100, Stop: 95, Target1: 110, Target2: 115}
	to := len(a.bars) - 1
	for _, w := range []float32{200, 280, 500, 1000} {
		plot := ui.Rect{X: 50, W: w, H: 600}
		left, width := a.chanCalloutLeft(plot, to)
		histogram := chanVPVRWidth(w, 30, true)
		if left < plot.X || left+width > plot.X+plot.W-histogram {
			t.Fatalf("width %.0f: card [%.1f, %.1f] overlaps VPVR [%.1f, %.1f]", w, left, left+width, plot.X+plot.W-histogram, plot.X+plot.W)
		}
	}
	plot := ui.Rect{X: 50, W: 1000, H: 600}
	a.indicators[1].Hidden = true
	left, width := a.chanCalloutLeft(plot, to)
	if left+width != plot.X+plot.W-8 {
		t.Fatal("hidden VPVR moved the cards")
	}
	a.indicators[1].Hidden = false
	for _, status := range []string{"invalidated", "target"} {
		s.plans[0].Status = status
		if a.chanCalloutsActive(to) || len(a.vpvrRightRegions(plot, to)) != 0 {
			t.Fatalf("%s plan still reserves VPVR space", status)
		}
		lo, hi := a.chanOverlayRange(&a.indicators[0], s, to, len(a.bars), 100, 101, false)
		if lo != 100 || hi != 101 {
			t.Fatalf("%s plan widened price range: [%v, %v]", status, lo, hi)
		}
	}
	s.plans[0].Status = "triggered"
	if !a.chanCalloutsActive(to) {
		t.Fatal("triggered plan must remain visible")
	}
	if a.chanCalloutsActive(to - 1) {
		t.Fatal("historical viewport should not reserve space for current plan")
	}
	a.indicators[0].Hidden = true
	if a.chanCalloutsActive(to) || chanVPVRWidth(1000, 60, false) != 600 {
		t.Fatal("hidden indicator should leave VPVR at its configured width")
	}
}

func TestChanAvoidsRightOverlayRegions(t *testing.T) {
	plot := ui.Rect{X: 0, Y: 0, W: 800, H: 600}
	pill := ui.Rect{X: 580, Y: 200, W: 210, H: 22}
	left, dy := chanAvoidRightRegions(plot, 630, 150, 180, 330, []ui.Rect{pill})
	if left+150 > pill.X-8 || dy != 0 {
		t.Fatalf("overlapping position pill not avoided: left=%v dy=%v", left, dy)
	}
	left, dy = chanAvoidRightRegions(plot, 630, 150, 350, 500, []ui.Rect{pill})
	if left != 630 || dy != 0 {
		t.Fatalf("unrelated position pill moved cards: left=%v dy=%v", left, dy)
	}
	wide := ui.Rect{X: 100, Y: 200, W: 690, H: 22}
	left, dy = chanAvoidRightRegions(plot, 630, 150, 180, 330, []ui.Rect{wide})
	if left != 630 || 180+dy < wide.Y+wide.H+8 {
		t.Fatalf("wide overlay should move cards vertically: left=%v dy=%v", left, dy)
	}
	vpvr := ui.Rect{X: 600, Y: 0, W: 200, H: 600}
	pill = ui.Rect{X: 390, Y: 200, W: 200, H: 22}
	left, dy = chanAvoidRightRegions(plot, 430, 150, 180, 330, []ui.Rect{vpvr, pill})
	if left+150 > pill.X-8 || dy != 0 {
		t.Fatalf("combined overlays not avoided: left=%v dy=%v", left, dy)
	}
}

func TestChanVPVRPreview(t *testing.T) {
	a := withIndicators(forkChanKind, "vpvr")
	a.set.Chart.WatchDetail = false
	a.chanShowPlan = true
	s := a.seriesFor(&a.indicators[0])
	price := a.bars[len(a.bars)-1].C
	s.planReady = true
	s.plans[0] = chanPlan{
		Long: true, Status: "waiting",
		EntryLow: price * 0.999, EntryHigh: price * 1.001, Trigger: price,
		Stop: price * 0.998, Target1: price * 1.002, Target2: price * 1.004,
	}
	tt := newTester(a, false)
	tt.Frame()
	shot(t, tt, "chan-vpvr-avoidance")
}

func TestChanReplayOverlayPreview(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.set.Chart.WatchDetail = false
	a.chanShowPlan = true
	a.replay.active = true
	last := a.bars[len(a.bars)-1]
	a.replay.sim.Pos = paperPosition{Side: 1, Qty: 1, Entry: last.C, Time: last.T}
	s := a.seriesFor(&a.indicators[0])
	s.planReady = true
	s.plans[0] = chanPlan{
		Long: true, Status: "waiting",
		EntryLow: last.C * 0.999, EntryHigh: last.C * 1.001, Trigger: last.C,
		Stop: last.C * 0.998, Target1: last.C * 1.002, Target2: last.C * 1.004,
	}
	tt := newTester(a, false)
	tt.Frame()
	shot(t, tt, "chan-replay-avoidance")
}
