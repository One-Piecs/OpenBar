package main

import "testing"

func TestHiddenPaneReleasesSpaceAndRestores(t *testing.T) {
	a := withIndicators("macd", "rsi")
	tt := newTester(a, true)
	defer tt.Close()
	h := a.boxH - timeH
	mainBefore, panes := a.layout(h)
	if len(panes) != 2 {
		t.Fatalf("initial panes: %v", panes)
	}
	originalHeight := a.indicators[0].Height
	hoverRow(t, tt, "MACD 12 26 9")
	click(t, tt, "隐藏指标")
	tt.Frame()
	mainAfter, panes := a.layout(h)
	if len(panes) != 1 || mainAfter <= mainBefore {
		t.Fatalf("hidden pane retained: main %v -> %v, panes %v", mainBefore, mainAfter, panes)
	}
	if !tt.HasText("显示指标") {
		t.Fatal("hidden indicator cannot be restored")
	}
	click(t, tt, "显示指标")
	tt.Frame()
	restored, panes := a.layout(h)
	if len(panes) != 2 || restored != mainBefore || a.indicators[0].Height != originalHeight {
		t.Fatalf("pane not restored: %v, %v", restored, panes)
	}
}

func TestHiddenPaneRestorableWhenLegendFolded(t *testing.T) {
	a := withIndicators("ma", "macd")
	a.indCollapsed = true
	a.indicators[1].Hidden = true
	tt := newTester(a, true)
	defer tt.Close()
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 0 {
		t.Fatalf("hidden pane remained: %v", panes)
	}
	if !tt.HasText("显示指标") {
		t.Fatal("restore button hidden by folded legend")
	}
	click(t, tt, "显示指标")
	tt.Frame()
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 1 {
		t.Fatalf("pane not restored: %v", panes)
	}
}

func TestHiddenIndicatorRestoresFromIndicatorList(t *testing.T) {
	a := withIndicators("macd")
	a.indicators[0].Hidden = true
	id, height := a.indicators[0].ID, a.indicators[0].Height
	tt := newTester(a, true)
	defer tt.Close()
	click(t, tt, "指标")
	tt.Type("macd")
	tt.Frame()
	if !tt.HasText("恢复 MACD") {
		t.Fatalf("missing restore control: %v", tt.Texts())
	}
	click(t, tt, "恢复 MACD")
	tt.Frame()
	if len(a.indicators) != 1 || a.indicators[0].ID != id || a.indicators[0].Height != height || a.indicators[0].Hidden {
		t.Fatalf("did not restore original instance: %+v", a.indicators)
	}
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 1 {
		t.Fatalf("pane not restored: %v", panes)
	}
}

func TestHiddenLongPaneRestoresFromCompactLegend(t *testing.T) {
	a := withIndicators("ma", "ma", "ma", "accum_pro")
	a.set.Chart.IndTitles = false
	a.set.Chart.WatchFolded = true
	a.indicators[3].Hidden = true
	a.set.OrderBook = true
	tt := newTester(a, true)
	defer tt.Close()
	tt.Resize(700, 600)
	tt.Frame()
	tt.Frame()
	button := findBounds(t, tt, "显示指标")
	t.Logf("button=%v chart=%v", button, a.bounds)
	if a.bounds.W <= 0 || a.bounds.W >= 450 {
		t.Fatalf("expected compact visible chart, got %v", a.bounds)
	}
	if !containsBounds(a.bounds, button) {
		t.Fatalf("restore outside chart: %v chart %v", button, a.bounds)
	}
	if !tt.HasText("ACCUM PRO OB") {
		t.Fatal("hidden indicator name is not visible")
	}
	shot(t, tt, "hidden-pane-narrow")
	click(t, tt, "显示指标")
	if a.indicators[3].Hidden {
		t.Fatal("hidden pane did not restore")
	}
}

func TestMultipleHiddenPanesShowLegendRestoreEntries(t *testing.T) {
	a := withIndicators("macd", "accum_pro", "ma")
	a.indicators[0].Hidden = true
	a.indicators[1].Hidden = true
	a.set.Chart.IndTitles = true
	a.set.Chart.IndInputs = true
	tt := newTester(a, true)
	defer tt.Close()
	if !tt.HasText("MACD") || !tt.HasText("ACCUM PRO OB") {
		t.Fatalf("missing hidden pane names in legend: %v", tt.Texts())
	}
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 0 {
		t.Fatalf("hidden panes retained space: %v", panes)
	}
	shot(t, tt, "hidden-pane-multi")
	click(t, tt, "显示指标")
	tt.Frame()
	if a.indicators[0].Hidden || !a.indicators[1].Hidden {
		t.Fatalf("unexpected hidden state after first restore: macd=%v accum=%v", a.indicators[0].Hidden, a.indicators[1].Hidden)
	}
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 1 {
		t.Fatalf("expected one restored pane, got %v", panes)
	}
	click(t, tt, "显示指标")
	tt.Frame()
	if a.indicators[1].Hidden {
		t.Fatal("second hidden pane did not restore")
	}
	if _, panes := a.layout(a.boxH - timeH); len(panes) != 2 {
		t.Fatalf("expected two restored panes, got %v", panes)
	}
}
