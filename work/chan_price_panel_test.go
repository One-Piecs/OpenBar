package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"candle/market"

	"github.com/egoist/mygo/ui"
)

func TestChanPriceDock(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := newTester(a, true)
	before := a.area.W
	ind := &a.indicators[0]
	openChanPriceDock(t, tt, a, "价位")
	tt.Frame()
	tt.Frame()
	if !a.set.ChanPricePane || a.set.OrderBook || a.modalOpen() {
		t.Fatal("price dock must be non-modal")
	}
	if math.Abs(float64(before-a.area.W)-(orderBookWidth+panelGap)) > 1.5 {
		t.Fatalf("expected dock width %d, before=%v after=%v", orderBookWidth, before, a.area.W)
	}
	if !tt.HasText("缠论分析") || !tt.HasText("后续走势预判") {
		t.Fatal("existing Chan detail not rendered in dock")
	}
	saved := loadSettings(a.file)
	if !chanShowCallouts(ind.Params) || !saved.ChanPricePane || !chanShowCallouts(saved.Charts[0].Indicators[0].Params) {
		t.Fatal("levels button did not persist both original callouts and dock")
	}
	click(t, tt, "价位")
	if a.set.ChanPricePane || chanShowCallouts(ind.Params) {
		t.Fatal("second click did not close dock and disable callouts")
	}
	click(t, tt, "价位")
	click(t, tt, "关闭缠论价位面板")
	if a.set.ChanPricePane || !chanShowCallouts(ind.Params) {
		t.Fatal("header close must close only the dock")
	}
}

func TestChanPriceDockIndependentWindows(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	// A wide viewport leaves enough room for all three existing-width docks.
	tt := ui.NewTester(a.render, 2200, 820)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	before := a.area.W
	a.toggleOrderBook()
	a.toggleGEX()
	tt.Frame()
	tt.Frame()
	openChanPriceDock(t, tt, a, "价位")
	if !a.set.ChanPricePane || !a.set.OrderBook || !a.set.GEX {
		t.Fatal("opening levels closed an independent dock")
	}
	for _, label := range []string{"缠论价位面板", "盘口深度", "期权 Gamma（GEX）"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing simultaneous dock %q", label)
		}
	}
	if math.Abs(float64(before-a.area.W)-(2*orderBookWidth+gexWidth+3*panelGap)) > 1.5 {
		t.Fatalf("combined dock widths: before=%v after=%v", before, a.area.W)
	}
	s := loadSettings(a.file)
	if !s.ChanPricePane || !s.OrderBook || !s.GEX {
		t.Fatal("all open states must persist independently")
	}
	click(t, tt, "关闭缠论价位面板")
	if a.set.ChanPricePane || !a.set.OrderBook || !a.set.GEX {
		t.Fatal("closing levels affected another dock")
	}
	openChanPriceDock(t, tt, a, "价位")
	a.toggleOrderBook()
	a.toggleGEX()
	if !a.set.ChanPricePane || a.set.OrderBook || a.set.GEX {
		t.Fatal("closing other docks affected levels")
	}
	a.toggleOrderBook()
	a.toggleGEX()
	if !a.set.ChanPricePane || !a.set.OrderBook || !a.set.GEX {
		t.Fatal("opening other docks affected levels")
	}
	a.toggleOrderBook()
	a.toggleGEX()
}

func TestChanPriceDockSettingsIndependent(t *testing.T) {
	s := parseSettings([]byte(`{"ChanPricePane":true,"OrderBook":true,"GEX":true}`))
	if !s.ChanPricePane || !s.OrderBook || !s.GEX {
		t.Fatal("independent saved docks must all be restored")
	}
	s = parseSettings([]byte(`{"OrderBook":true}`))
	if s.ChanPricePane || !s.OrderBook {
		t.Fatal("legacy order book preference changed")
	}
}

func TestChanPriceDockWatchWidthAccountsForBoth(t *testing.T) {
	a := testApp()
	a.winW = chartMinW + 2*orderBookWidth + watchMinW + 40
	a.set.OrderBook, a.set.ChanPricePane = true, true
	if got := a.watchMaxWidth(); got != watchMinW+40 {
		t.Fatalf("both dock widths must be reserved: %v", got)
	}
}

// Old settings default to callouts on and the new dock closed. The original
// button still turns callouts off on the first click; the next turns both on.
func openChanPriceDock(t *testing.T, tt *ui.Tester, a *application, label string) {
	t.Helper()
	if a.set.ChanPricePane {
		return
	}
	click(t, tt, label)
	if !a.set.ChanPricePane {
		click(t, tt, label)
	}
	if !a.set.ChanPricePane {
		t.Fatal("levels button did not open Chan dock")
	}
}

func TestChanPriceDockResize(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := ui.NewTester(a.render, 2200, 820)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	openChanPriceDock(t, tt, a, "价位")
	tt.Frame()
	tt.Frame()
	drag := func(dx float32) {
		t.Helper()
		edge, ok := tt.Find("拖动调整缠论价位面板的宽度")
		if !ok {
			t.Fatal("missing Chan resize grip")
		}
		x, y := edge.X+edge.W/2, edge.Y+edge.H*3/4
		tt.Press(testPoint(x, y), 0)
		for i := 1; i <= 4; i++ {
			tt.MoveTo(testPoint(x+dx*float32(i)/4, y))
			tt.Frame()
		}
		tt.Release(testPoint(x+dx, y))
		tt.Frame()
		tt.Frame()
	}
	before := a.area.W
	drag(-100)
	want := float64(orderBookWidth + 100)
	if a.set.ChanPriceW != want || loadSettings(a.file).ChanPriceW != want {
		t.Fatalf("width not saved: %v", a.set.ChanPriceW)
	}
	if math.Abs(float64(before-a.area.W)-100) > 1.5 {
		t.Fatalf("chart did not resize: before=%v after=%v", before, a.area.W)
	}
	click(t, tt, "关闭缠论价位面板")
	a.toggleChanPricePane()
	tt.Frame()
	tt.Frame()
	if a.chanPriceWidth() != float32(want) {
		t.Fatal("reopening lost preferred width")
	}
	drag(500)
	if a.chanPriceWidth() != chanPriceMinW {
		t.Fatalf("minimum width: %v", a.chanPriceWidth())
	}
	drag(-800)
	if a.chanPriceWidth() != chanPriceMaxW {
		t.Fatalf("maximum width: %v", a.chanPriceWidth())
	}
}

func TestChanPriceDockWidthConstraints(t *testing.T) {
	a := testApp()
	a.set.DrawTools = false
	a.set.Chart.Watchlist = ""
	a.set.Chart.WatchFolded = false
	a.set.ChanPricePane, a.set.OrderBook, a.set.GEX = true, true, true
	a.set.ChanPriceW = 500
	a.winW = chartMinW + watchMinW + orderBookWidth + gexWidth + 400
	if got := a.chanPriceWidth(); got != 400 {
		t.Fatalf("constrained width: %v", got)
	}
	if got := a.watchMaxWidth(); got != watchMinW {
		t.Fatalf("watch width did not reserve resized Chan dock: %v", got)
	}
	if a.set.ChanPriceW != 500 {
		t.Fatal("temporary layout overwrote preference")
	}
	a.winW += 200
	if got := a.chanPriceWidth(); got != 500 {
		t.Fatalf("preferred width not restored: %v", got)
	}
	s := parseSettings([]byte(`{"ChanPricePane":true,"ChanPriceW":480,"OrderBook":true}`))
	if s.ChanPriceW != 480 || !s.ChanPricePane || !s.OrderBook {
		t.Fatal("width and independent pane states did not round-trip")
	}
}

// Chan and Wave are independent dock launchers, not exclusive detail pages.
// The Chan launcher must not alter the original chart callout parameter.
func TestChanDetailTabTogglesIndependentDock(t *testing.T) {
	a := withIndicators(forkChanKind, "wave")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = true
	a.set.Chart.WatchDetailH = 600
	ind := a.findIndicatorByKind(forkChanKind)
	ind.fix()
	ind.Params[7] = 0
	tt := ui.NewTester(a.render, 2200, 900)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"行情", "缠论", "波浪"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing detail launcher %q", label)
		}
	}
	click(t, tt, "缠论")
	tt.Frame()
	tt.Frame()
	if !a.set.ChanPricePane || a.detailTab != detailTabQuote || chanShowCallouts(ind.Params) {
		t.Fatal("Chan launcher changed the selected detail page or chart callouts")
	}
	if !tt.HasText("缠论价位面板") {
		t.Fatal("Chan dock did not render")
	}
	click(t, tt, "波浪")
	tt.Frame()
	tt.Frame()
	if !a.set.ChanPricePane || !a.set.WavePane || a.detailTab != detailTabQuote {
		t.Fatal("Chan and Wave must remain independent")
	}
	saved := loadSettings(a.file)
	if !saved.ChanPricePane || !saved.WavePane {
		t.Fatal("both launcher states must persist")
	}
	click(t, tt, "缠论")
	if a.set.ChanPricePane || !a.set.WavePane || chanShowCallouts(ind.Params) {
		t.Fatal("closing Chan via launcher affected Wave or chart callouts")
	}
	click(t, tt, "缠论")
	click(t, tt, "关闭缠论价位面板")
	if a.set.ChanPricePane || !a.set.WavePane {
		t.Fatal("header close must update the same Chan state")
	}
}

func TestChanDetailLauncherVisibility(t *testing.T) {
	a := withIndicators(forkChanKind, "wave")
	hasChan := func() bool {
		for _, tab := range a.watchDetailTabList() {
			if tab.tab == detailTabChan {
				return true
			}
		}
		return false
	}
	if !hasChan() {
		t.Fatal("visible Chan must expose launcher")
	}
	a.findIndicatorByKind(forkChanKind).Hidden = true
	if hasChan() {
		t.Fatal("hidden Chan must not expose launcher")
	}
}

func TestChanWorkspacePagesPreserveDock(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := newTester(a, true)
	openChanPriceDock(t, tt, a, "价位")
	tt.Frame()
	tt.Frame()
	ind := a.findIndicatorByKind(forkChanKind)
	before := a.seriesFor(ind).chanSeriesState
	for _, tc := range []struct {
		tab, visible string
		page         chanWorkspacePage
	}{
		{"结构", "历史信号与中枢", chanWorkspaceStructure},
		{"跟踪", "方向计分板 · 未来12根收盘K线", chanWorkspaceTracking},
		{"研究", "CHAN 专项验证", chanWorkspaceResearch},
		{"总览", "后续走势预判", chanWorkspaceOverview},
	} {
		click(t, tt, tc.tab)
		tt.Frame()
		tt.Frame()
		if a.chanWorkspacePage != tc.page || !tt.HasText(tc.visible) {
			t.Fatalf("page %s not rendered", tc.tab)
		}
		if a.seriesFor(ind).chanSeriesState != before || !a.set.ChanPricePane || !chanShowCallouts(ind.Params) {
			t.Fatal("page switch reset analysis or dock")
		}
	}
	if chanWorkspacePage(255).key() != "overview" {
		t.Fatal("invalid tab must fall back to overview")
	}
}

// A queued worker never reaches a real feed in this offline UI test.
// The monitor must be driven by the dock even when its controls are hidden.
func TestChanWorkspaceMonitorAcrossTabs(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := newTester(a, true)
	openChanPriceDock(t, tt, a, "价位")
	tt.Frame()
	tt.Frame()
	syms := chanWatchSymbols(a.watchedSymbols())
	if len(syms) == 0 {
		t.Fatal("fixture needs watch symbols")
	}
	m := &chanWatchMonitor{Key: a.chanMonitorKey(syms), Interval: a.interval, Scope: &market.ChartEndpointScope{}, Next: time.Now().Add(time.Hour)}
	a.chanMonitor = m
	defer a.stopChanMonitor()
	for _, label := range []string{"跟踪", "研究", "总览"} {
		click(t, tt, label)
		tt.Frame()
		if a.chanMonitor != m || m.Busy {
			t.Fatalf("navigation stopped monitor or started early on %s", label)
		}
	}
	var jobs []func()
	a.spawn = func(f func()) { jobs = append(jobs, f) }
	m.Next = time.Now().Add(-time.Second)
	a.tickChanMonitor()
	tt.Frame()
	tt.Frame()
	if a.chanMonitor != m || !m.Busy || m.Cancel == nil || len(jobs) == 0 {
		t.Fatal("hidden monitor controls prevented due scan")
	}
	// The in-flight cancellation belongs to the same worker after switching
	// pages. A second scan would replace it and fail the close assertion.
	cancel := m.Cancel
	cancelled := false
	m.Cancel = func() { cancelled = true; cancel() }
	click(t, tt, "结构")
	tt.Frame()
	click(t, tt, "研究")
	tt.Frame()
	if a.chanMonitor != m || !m.Busy || cancelled {
		t.Fatal("navigation interrupted an in-flight scan")
	}
	click(t, tt, "关闭缠论价位面板")
	if a.chanMonitor != nil || !cancelled {
		t.Fatal("closing dock failed to cancel original in-flight scan")
	}
	// Intentionally do not execute queued network workers.
}
