package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWaveDockIndependentResize(t *testing.T) {
	a := withIndicators("wave", forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := ui.NewTester(a.render, 2600, 900)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.Frame()
	a.toggleWavePane()
	a.toggleChanPricePane()
	a.toggleOrderBook()
	a.toggleGEX()
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"波浪面板", "缠论价位面板", "盘口深度", "期权 Gamma（GEX）"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing independent dock %s", label)
		}
	}
	edge, ok := tt.Find("拖动调整波浪面板的宽度")
	if !ok {
		t.Fatal("missing Wave resize grip")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H*3/4
	before := a.waveDockWidth()
	tt.Press(testPoint(x, y), 0)
	for i := 1; i <= 4; i++ {
		tt.MoveTo(testPoint(x-20*float32(i), y))
		tt.Frame()
	}
	tt.Release(testPoint(x-80, y))
	tt.Frame()
	tt.Frame()
	if got := a.waveDockWidth(); got != before+80 {
		t.Fatalf("Wave width: %v, wanted %v", got, before+80)
	}
	s := loadSettings(a.file)
	if s.WavePaneW != float64(before+80) || !s.WavePane || !s.ChanPricePane || !s.OrderBook || !s.GEX {
		t.Fatal("independent preferences not saved")
	}
	click(t, tt, "关闭波浪面板")
	if a.set.WavePane || !a.set.ChanPricePane || !a.set.OrderBook || !a.set.GEX || a.activeWaveIndicator() == nil {
		t.Fatal("closing Wave changed other docks or indicator")
	}
}

// Exercise simultaneous docks using unique page labels, then move one dock.
// The other dock and both selected views must survive the placement change.
func TestAnalysisWorkspaceIndependentPages(t *testing.T) {
	a := withIndicators(forkChanKind, "wave")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := ui.NewTester(a.render, 2200, 1000)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	a.toggleChanPricePane()
	a.toggleWavePane()
	tt.Frame()
	tt.Frame()
	click(t, tt, "研究")
	tt.Frame()
	tt.Frame()
	click(t, tt, "推演")
	tt.Frame()
	tt.Frame()
	if a.chanWorkspacePage != chanWorkspaceResearch || a.waveWorkspacePage != waveWorkspaceScenario {
		t.Fatal("two docks share page selection")
	}
	click(t, tt, "缠论价位面板 · 停靠底部")
	tt.Frame()
	tt.Frame()
	if !a.chanBottomDock() || !a.waveRightDock() || a.chanWorkspacePage != chanWorkspaceResearch || a.waveWorkspacePage != waveWorkspaceScenario {
		t.Fatal("moving Chan dock affected Wave or selected pages")
	}
	click(t, tt, "关闭波浪面板")
	if a.set.WavePane || !a.set.ChanPricePane || a.chanWorkspacePage != chanWorkspaceResearch {
		t.Fatal("closing Wave affected Chan workspace")
	}
}
