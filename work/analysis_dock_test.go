package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAnalysisDockBottomLayoutAndPersistence(t *testing.T) {
	a := withIndicators(forkChanKind, "wave")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := ui.NewTester(a.render, 2200, 1000)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.Frame()
	tt.Frame()
	before := a.area
	a.toggleChanPricePane()
	a.toggleWavePane()
	tt.Frame()
	tt.Frame()
	right := a.area
	click(t, tt, "缠论价位面板 · 停靠底部")
	tt.Frame()
	tt.Frame()
	if !a.chanBottomDock() || !a.waveRightDock() || a.area.W <= right.W || a.area.H >= right.H {
		t.Fatalf("Chan move failed: before=%+v right=%+v mixed=%+v", before, right, a.area)
	}
	click(t, tt, "波浪面板 · 停靠底部")
	tt.Frame()
	tt.Frame()
	if !a.waveBottomDock() || !a.chanBottomDock() || math.Abs(float64(a.area.W-before.W)) > 1.5 {
		t.Fatalf("both bottom docks must release side width: %+v vs %+v", a.area, before)
	}
	saved := loadSettings(a.file)
	if !saved.ChanPriceBottom || !saved.WavePaneBottom || !saved.ChanPricePane || !saved.WavePane {
		t.Fatal("independent placement not saved")
	}
	click(t, tt, "缠论价位面板 · 停靠右侧")
	tt.Frame()
	tt.Frame()
	if !a.chanRightDock() || !a.waveBottomDock() {
		t.Fatal("move affected other dock")
	}
	click(t, tt, "关闭波浪面板")
	if a.set.WavePane || !a.set.WavePaneBottom || !a.set.ChanPricePane {
		t.Fatal("close changed saved placement or other dock")
	}
}

func TestAnalysisDockHeightBudget(t *testing.T) {
	a := testApp()
	a.winH = 900
	a.set.ChanPricePane, a.set.ChanPriceBottom = true, true
	a.set.WavePane, a.set.WavePaneBottom = true, true
	a.set.ChanPriceH, a.set.WavePaneH = 500, 400
	a.set.Chart.Watchlist = "bottom"
	a.set.Chart.WatchH = 200
	ch, w := a.analysisDockHeights()
	if ch+w > a.analysisDockBudget() || ch < 0 || w < 0 {
		t.Fatalf("height overflow %v %v", ch, w)
	}
	if a.set.ChanPriceH != 500 || a.set.WavePaneH != 400 {
		t.Fatal("temporary constraint changed settings")
	}
	a.winH = 2000
	ch, w = a.analysisDockHeights()
	if ch != 500 || w != 400 {
		t.Fatalf("preferred heights not restored %v %v", ch, w)
	}
	s := parseSettings([]byte(`{"ChanPricePane":true,"WavePane":true}`))
	if s.ChanPriceBottom || s.WavePaneBottom {
		t.Fatal("legacy placement changed")
	}
}

func TestAnalysisDockBudgetReservesBottomBar(t *testing.T) {
	a := testApp()
	a.winH = 600
	a.set.ChanPricePane, a.set.ChanPriceBottom = true, true
	a.set.Chart.Watchlist = "hidden"
	want := float32(600 - topChrome - bottomBarH - chartMinH)
	if got := a.analysisDockBudget(); got != want {
		t.Fatalf("budget %v want %v", got, want)
	}
	a.winH = 100
	if ch, w := a.analysisDockHeights(); ch != 0 || w != 0 {
		t.Fatalf("negative or overflowing height: %v %v", ch, w)
	}
}
