package main

import (
	"testing"
	"time"
)

// Each way of the replay bar's menu starts the replay where it says, and 回放
// starts the next one the way last picked.
func TestReplayStartModes(t *testing.T) {
	a := savedApp(t)
	tt := newTester(a, false)
	n := len(a.bars)
	r := &a.replay
	pick := func(mode string) {
		t.Helper()
		click(t, tt, "回放起点")
		click(t, tt, mode)
	}
	click(t, tt, "回放")
	shot(t, tt, "modes-picking")
	pick("最早可用日期")
	if !r.active || r.picking || r.cut != 0 || len(r.full) != n {
		t.Fatalf("first: active %v, picking %v, cut %d of %d", r.active, r.picking, r.cut, len(r.full))
	}
	pick("随机 K 线")
	if !r.active || r.picking || r.atEnd() {
		t.Fatalf("random: active %v, picking %v, cut %d", r.active, r.picking, r.cut)
	}
	click(t, tt, "退出回放")
	a.set = loadSettings(a.file)
	click(t, tt, "回放")
	if a.set.ReplayMode != replayRandom || !r.active || r.picking {
		t.Fatalf("回放 again in %q: active %v, picking %v", a.set.ReplayMode, r.active, r.picking)
	}
	click(t, tt, "回放起点")
	shot(t, tt, "modes-menu")
	click(t, tt, "选择日期")
	a.gotoText = time.UnixMilli(r.full[300].T + 60_000).In(a.set.Chart.loc()).Format(gotoLayouts[0])
	shot(t, tt, "modes-date")
	click(t, tt, "开始回放")
	if a.gotoOpen || r.restoring() || r.cut != 300 || len(a.bars) != 301 {
		t.Fatalf("date: open %v, restoring %v, cut %d, %d bars", a.gotoOpen, r.restoring(), r.cut, len(a.bars))
	}
	shot(t, tt, "modes-bar")
	pick("选择 K 线")
	if !r.picking || a.set.ReplayMode != "" {
		t.Fatalf("bar: picking %v, mode %q", r.picking, a.set.ReplayMode)
	}
}

// A loop's ends are picked each of the four ways, in either order; played to
// its last bar it starts over, a trade open or not, and switched off it goes
// on past.
func TestReplayLoop(t *testing.T) {
	a := savedApp(t)
	for i := range a.bars {
		a.bars[i].T = 1_767_225_600_000 + int64(i)*3_600_000 // from 2026-01-01
	}
	tt := newTester(a, false)
	n := len(a.bars)
	r := &a.replay
	pickMode := func(mode string) {
		t.Helper()
		click(t, tt, "回放起点")
		click(t, tt, mode)
	}
	clickBar := func(i int) {
		t.Helper()
		tt.MoveTo(testPoint(barX(a, i), chartTop(a)+200))
		tt.Frame()
		tt.ClickAt(testPoint(barX(a, i), chartTop(a)+200))
		tt.Frame()
		tt.Frame()
	}
	// around plays the loop through once, from bar i to bar j and back.
	around := func(way string, i, j int) {
		t.Helper()
		if !r.active || r.picking || r.cut != i {
			t.Fatalf("%s: active %v, picking %v, at %d, want %d", way, r.active, r.picking, r.cut, i)
		}
		for at := i + 1; at <= j; at++ {
			if a.replayStep(1); r.cut != at {
				t.Fatalf("%s: stepped to %d, want %d", way, r.cut, at)
			}
		}
		if a.replayStep(1); r.cut != i || len(a.bars) != i+1 {
			t.Fatalf("%s: past the end %d went to %d with %d bars, want %d", way, j, r.cut, len(a.bars), i)
		}
		tt.Frame()
		tt.Frame()
	}

	click(t, tt, "回放")
	click(t, tt, "区间循环")
	clickBar(n - 40)
	tt.MoveTo(testPoint(barX(a, n-50), chartTop(a)+200))
	tt.Frame()
	shot(t, tt, "loop-picking")
	clickBar(n - 50) // the start, clicked second
	around("bar", n-50, n-40)
	a.replayStep(1)
	a.replayStep(1)
	tt.Frame()
	tt.Frame()
	click(t, tt, "买入")
	for range 8 {
		a.replayStep(1)
	}
	tt.Frame()
	tt.Frame()
	shot(t, tt, "loop-bar")
	if len(r.sim.Positions) != 1 {
		t.Fatalf("%d positions", len(r.sim.Positions))
	}
	a.replayStep(1) // back before the trade, and on bar by bar still
	around("trade", n-50, n-40)

	pickMode("选择日期")
	stamp := func(i int) string {
		return time.UnixMilli(r.full[i].T).In(a.set.Chart.loc()).Format(gotoLayouts[0])
	}
	a.gotoText, a.gotoEnd = stamp(120), stamp(100)
	a.publishUI()
	tt.Frame()
	shot(t, tt, "loop-date")
	a.submitGoto()
	around("date", 100, 120)

	pickMode("最早可用日期")
	if !r.picking || r.pickFrom != r.full[0].T {
		t.Fatalf("first: picking %v from %d", r.picking, r.pickFrom)
	}
	clickBar(90)
	around("first", 0, 90)

	pickMode("随机 K 线")
	from, to := firstBarAt(r.full, r.loopFrom), firstBarAt(r.full, r.loopTo)-1
	if from >= to || to > n-2 {
		t.Fatalf("random: %d to %d of %d", from, to, n)
	}
	around("random", from, to)

	for !r.loopEnds() {
		a.replayStep(1)
	}
	tt.Frame()
	tt.Frame()
	click(t, tt, "播放")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if !r.playing || r.cut != from {
		t.Fatalf("played past the end: playing %v, at %d, want %d", r.playing, r.cut, from)
	}
	click(t, tt, "暂停")
	for !r.loopEnds() {
		a.replayStep(1)
	}
	tt.Frame()
	tt.Frame()
	click(t, tt, "区间循环")
	if a.replayStep(1); r.cut != to+1 {
		t.Fatalf("the loop off, stepped to %d, want %d", r.cut, to+1)
	}
}
