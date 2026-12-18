package main

import (
	"testing"
	"time"
)

func TestChanPlanFollowsContinuousReplay(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.bars = closedTestBars(130, 3_600_000)
	a.set.Chart.WatchDetail = false
	a.set.ReplaySpeed = 10
	a.chanShowPlan = true
	a.cutAt(79)
	a.spawn = func(fn func()) { fn() }
	tt := newTester(a, false)
	ind := &a.indicators[0]
	if plan, visible := a.chanChartPlan(a.seriesFor(ind)); !visible || plan.Through != a.bars[79].T {
		t.Fatalf("initial replay plan is not ready: %+v", plan)
	}

	// Keep any higher-period or calibration worker pending while playback runs.
	a.spawn = func(func()) {}
	click(t, tt, "播放")
	for range 6 {
		tt.Advance(105 * time.Millisecond)
		tt.Frame()
		bars := a.chanClosedInput()
		plan, visible := a.chanChartPlan(a.seriesFor(ind))
		want := rebuildChanPlans(bars, false)[0]
		if !visible || plan != want {
			t.Fatalf("playing at cut %d: visible=%v plan=%+v, want %+v", a.replay.cut, visible, plan, want)
		}
	}
	if !a.replay.playing || a.replay.cut < 84 {
		t.Fatalf("continuous replay did not advance: cut=%d playing=%v", a.replay.cut, a.replay.playing)
	}
}

func TestChanPlanReplayBootstrapCatchesUp(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.bars = closedTestBars(120, 3_600_000)
	a.set.Chart.WatchDetail = false
	a.set.ReplaySpeed = 10
	a.chanShowPlan = true
	a.cutAt(74)
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	atCut := len(jobs)
	if atCut == 0 {
		t.Fatal("expected replay plan work to start at the initial cut")
	}

	tt := newTester(a, false)
	click(t, tt, "播放")
	tt.Advance(420 * time.Millisecond)
	tt.Frame()
	if !a.replay.playing || a.replay.cut <= 74 {
		t.Fatalf("replay did not advance while the initial work was pending: %d", a.replay.cut)
	}
	for _, run := range jobs[:atCut] {
		run()
	}
	tt.Frame()
	bars := a.chanClosedInput()
	want := rebuildChanPlans(bars, false)[0]
	if plan, visible := a.chanChartPlan(s); !visible || plan != want {
		t.Fatalf("completed work should catch up to cut %d: visible=%v plan=%+v, want %+v", a.replay.cut, visible, plan, want)
	}
}

func TestChanPlanReplayBootstrapRejectsLaterCut(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.bars = closedTestBars(120, 3_600_000)
	a.set.Chart.WatchDetail = false
	a.chanShowPlan = true
	a.cutAt(79)
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	atCut := len(jobs)
	if atCut == 0 {
		t.Fatal("expected replay plan work at cut 79")
	}

	tt := newTester(a, false)
	click(t, tt, "退一步")
	if a.replay.cut != 78 {
		t.Fatalf("step back reached cut %d, want 78", a.replay.cut)
	}
	for _, run := range jobs[:atCut] {
		run()
	}
	tt.Frame()
	if plan, visible := a.chanChartPlan(s); visible || s.planReady {
		t.Fatalf("published a plan from after the current cut: %+v", plan)
	}
	a.seriesFor(ind)
	if len(jobs) <= atCut {
		t.Fatal("expected replay plan to be rebuilt after stepping back")
	}
	for _, run := range jobs[atCut:] {
		run()
	}
	tt.Frame()
	want := rebuildChanPlans(a.chanClosedInput(), false)[0]
	if plan, visible := a.chanChartPlan(s); !visible || plan != want {
		t.Fatalf("rebuilt plan at cut 78: visible=%v plan=%+v, want %+v", visible, plan, want)
	}
}
