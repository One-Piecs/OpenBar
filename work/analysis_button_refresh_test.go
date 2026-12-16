package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestChanButtonsClickAcrossRefresh(t *testing.T) {
	for _, tc := range []struct {
		name, label       string
		dock, startInPlan bool
		selected          func(*application) bool
	}{
		{"chart levels", "价位", false, false, func(a *application) bool { return !a.set.ChanPricePane }},
		{"chart plan", "计划", false, false, func(a *application) bool { return a.chanShowPlan }},
		{"chart forecast", "预判", false, true, func(a *application) bool { return !a.chanShowPlan }},
		{"chart short", "做空", false, true, func(a *application) bool { return a.chanShort }},
		{"dock plan", "计划", true, false, func(a *application) bool { return a.chanShowPlan }},
		{"dock short", "做空", true, true, func(a *application) bool { return a.chanShort }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := withIndicators(forkChanKind)
			a.set.ChanPricePane = true
			a.set.ChanPriceW = 450
			a.chanShowPlan = tc.startInPlan
			tt := newTester(a, true)
			p := chanButtonPoint(t, tt, tc.label, tc.dock)
			slowAnalysisClick(tt, a, p)
			if !tc.selected(a) {
				t.Fatal("click was lost during a refresh")
			}
		})
	}
}

func chanButtonPoint(t *testing.T, tt *ui.Tester, label string, inDock bool) ui.Point {
	t.Helper()
	dock, ok := tt.Find("缠论价位面板")
	if !ok {
		t.Fatal("missing Chan dock")
	}
	for _, btn := range tt.AccessAll() {
		if btn.Name == label && btn.Role == ui.RoleButton && !btn.Offscreen && (btn.Bounds.X >= dock.X) == inDock {
			return btn.Bounds.Center()
		}
	}
	t.Fatalf("missing button %q (dock=%v)", label, inDock)
	return ui.Point{}
}

func slowAnalysisClick(tt *ui.Tester, a *application, p ui.Point) {
	tt.Press(p, 0)
	for range 3 {
		a.cell.repaintData()
		a.refreshAnalysisUI()
		tt.Advance(120 * time.Millisecond)
		tt.Frame()
	}
	tt.Release(p)
	tt.Frame()
	tt.Frame()
}

func TestWaveSettingsClickAcrossRefresh(t *testing.T) {
	a := withIndicators("wave")
	a.set.WavePane = true
	tt := newTester(a, true)
	r, ok := tt.Find("分析设置")
	if !ok {
		t.Fatal("missing Wave settings button")
	}
	tt.Press(r.Center(), 0)
	a.cell.repaintData()
	tt.Frame()
	tt.CancelPress()
	tt.Frame()
	if a.waveWorkspaceSettingsOpen {
		t.Fatal("canceled press opened Wave settings")
	}
	slowAnalysisClick(tt, a, r.Center())
	if !a.waveWorkspaceSettingsOpen || !tt.HasText("精细") {
		t.Fatal("Wave settings did not open and render after release")
	}
}
