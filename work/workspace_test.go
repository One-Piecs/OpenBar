package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 存为模板 keeps the chart's indicators by name; on a chart with none, a
// click on the template puts them all back as they were set, and the file
// keeps the template.
func TestIndicatorTemplate(t *testing.T) {
	a := withIndicators("ma", "macd")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.indicators[0].Params[0] = 33
	tt := newTester(a, true)
	click(t, tt, "指标")
	click(t, tt, "指标模板")
	click(t, tt, "把图上的指标存为模板")
	shot(t, tt, "template-naming")
	click(t, tt, "保存")
	shot(t, tt, "templates")
	if len(a.set.Templates) != 1 || a.set.Templates[0].Name != "MA + MACD" {
		t.Fatalf("templates after 存为模板: %+v", a.set.Templates)
	}
	for _, ind := range append([]indicator(nil), a.indicators...) {
		a.deleteIndicator(ind.ID)
	}
	tt.Frame()
	click(t, tt, "套用模板 MA + MACD")
	if len(a.indicators) != 2 || a.indicators[0].Kind != "ma" || a.indicators[0].Params[0] != 33 || a.indicators[1].Kind != "macd" {
		t.Fatalf("after applying: %+v", a.indicators)
	}
	a.indicators[0].Params[0] = 7
	if a.set.Templates[0].Indicators[0].Params[0] != 33 {
		t.Fatal("the chart shares its indicators with the template")
	}
	if s := loadSettings(a.file); len(s.Templates) != 1 || len(s.Templates[0].Indicators) != 2 {
		t.Fatalf("read back %+v", s.Templates)
	}
	// The + on a template adds its indicators after the chart's own.
	click(t, tt, "追加模板 MA + MACD")
	if n := len(a.indicators); n != 4 || a.indicators[0].Params[0] != 7 || a.indicators[2].Params[0] != 33 {
		t.Fatalf("after adding: %+v", a.indicators)
	}
	ids := map[int64]bool{}
	for _, ind := range a.indicators {
		ids[ind.ID] = true
	}
	if len(ids) != 4 {
		t.Fatalf("indicators share ids: %+v", a.indicators)
	}
}

// 保存当前布局 keeps the layout and its charts; after another layout and
// market, a click on it brings both back, the charts loading their bars.
func TestSavedLayout(t *testing.T) {
	a := layoutApp("2h", [2]string{"ETHUSDT", "5m"})
	a.file = filepath.Join(t.TempDir(), "settings.json")
	k, _ := kindOf("rsi")
	a.on(a.cells[1], func() { a.addIndicator(k) })
	tt := newTester(a, true)
	click(t, tt, "选择布局")
	click(t, tt, "保存当前布局")
	shot(t, tt, "layout-naming")
	click(t, tt, "保存")
	shot(t, tt, "saved-layouts")
	if len(a.set.Workspaces) != 1 || a.set.Workspaces[0].Name != "我的布局 1" || len(a.set.Workspaces[0].Charts) != 2 {
		t.Fatalf("workspaces after saving: %+v", a.set.Workspaces)
	}
	a.set.NoAutosave = true
	a.setLayout("s")
	a.open("SOLUSDT", "1d")
	tt.Frame()
	if !a.layoutMenu {
		click(t, tt, "选择布局")
	}
	tt.Advance(time.Second)
	click(t, tt, "打开布局 我的布局 1")
	if a.set.Layout != "2h" || a.shownCells() != 2 || len(a.cells) != 2 {
		t.Fatalf("layout %q, %d charts", a.set.Layout, len(a.cells))
	}
	if c := a.cells[0]; c.symbol != "BTCUSDT" || c.interval != "1h" {
		t.Fatalf("first chart %s %s", c.symbol, c.interval)
	}
	if c := a.cells[1]; c.symbol != "ETHUSDT" || c.interval != "5m" || len(c.indicators) != 1 || c.indicators[0].Kind != "rsi" || c.share == nil {
		t.Fatalf("second chart %s %s %+v, feed %v", c.symbol, c.interval, c.indicators, c.share)
	}
	if _, ok := a.feeds[a.feedKey("SOLUSDT", "1d")]; ok || len(a.feeds) != 2 {
		t.Fatalf("%d feeds, SOL's still asked for", len(a.feeds))
	}
	if s := loadSettings(a.file); s.Layout != "2h" || len(s.Workspaces) != 1 || s.Workspaces[0].Charts[1].Symbol != "ETHUSDT" || s.Workspace != "我的布局 1" {
		t.Fatalf("read back %q %+v, current %q", s.Layout, s.Workspaces, s.Workspace)
	}
}

// The charts being a saved layout, a change to them is written to it as it is
// made, and a tab beside them is not; with autosave off, ⌘S writes it.
func TestLayoutAutosave(t *testing.T) {
	a := layoutApp("2h", [2]string{"ETHUSDT", "5m"})
	a.file = filepath.Join(t.TempDir(), "settings.json")
	tt := newTester(a, true)
	press(tt, ui.Cmd, ui.KeyS) // no name yet: asks for one
	shot(t, tt, "ws-naming")
	click(t, tt, "保存")
	a.setPopup(&a.layoutMenu, false)
	saved := func() string {
		w := loadSettings(a.file).Workspaces[0]
		return w.Layout + " " + w.Charts[0].Symbol + " " + w.Charts[0].Interval
	}
	a.open("SOLUSDT", "4h")
	if got := saved(); got != "2h SOLUSDT 4h" {
		t.Fatalf("autosaved %q", got)
	}
	k, _ := kindOf("rsi")
	a.addIndicator(k)
	a.indicators[0].Params[0] = 33
	a.save()
	if inds := loadSettings(a.file).Workspaces[0].Charts[0].Indicators; len(inds) != 1 || inds[0].Params[0] != 33 {
		t.Fatalf("autosaved indicators %+v", inds)
	}

	// Another tab is no saved layout: what it shows stays out of this one.
	press(tt, ui.Cmd, ui.KeyT)
	a.setLayout("s")
	a.open("XRPUSDT", "1d")
	if got := saved(); a.set.Workspace != "" || got != "2h SOLUSDT 4h" {
		t.Fatalf("from another tab: %q, tab is %q", got, a.set.Workspace)
	}
	a.showTab(0)
	if s := loadSettings(a.file); s.Workspace != "我的布局 1" || saved() != "2h SOLUSDT 4h" {
		t.Fatalf("back on its tab: %q, %q", s.Workspace, saved())
	}

	a.setPopup(&a.layoutMenu, true)
	tt.Frame()
	click(t, tt, "自动保存")
	a.setPopup(&a.layoutMenu, false)
	a.open("BTCUSDT", "1h")
	if got := saved(); got != "2h SOLUSDT 4h" {
		t.Fatalf("saved with autosave off: %q", got)
	}
	tt.Frame()
	press(tt, ui.Cmd, ui.KeyS)
	if got := saved(); got != "2h BTCUSDT 1h" {
		t.Fatalf("after ⌘S: %q", got)
	}
}

// The layout menu starts, copies, renames and deletes saved layouts, the
// charts being the one started or copied from then on.
func TestLayoutMenuManages(t *testing.T) {
	a := layoutApp("2h", [2]string{"ETHUSDT", "5m"})
	a.saveWorkspace("早盘")
	tt := newTester(a, true)
	do := func(item, name string, want ...string) {
		t.Helper()
		a.setPopup(&a.layoutMenu, true)
		tt.Frame()
		click(t, tt, item)
		if name != "" {
			a.wsName = name
			click(t, tt, "保存")
		}
		var names []string
		for _, w := range a.set.Workspaces {
			names = append(names, w.Name)
		}
		if !slices.Equal(names, want) {
			t.Fatalf("%s: %v, want %v", item, names, want)
		}
	}
	do("创建副本…", "副本", "早盘", "副本")
	a.open("SOLUSDT", "4h")
	if ws := a.set.Workspaces; a.set.Workspace != "副本" || ws[0].Charts[0].Symbol != "BTCUSDT" || ws[1].Charts[0].Symbol != "SOLUSDT" {
		t.Fatalf("the copy, shown as %q, is not on its own: %+v", a.set.Workspace, ws)
	}
	do("重命名布局…", "晚盘", "早盘", "晚盘")
	if a.set.Workspace != "晚盘" {
		t.Fatalf("renamed, the charts are %q", a.set.Workspace)
	}
	do("新建布局…", "新的", "早盘", "晚盘", "新的")
	if a.set.Workspace != "新的" || a.shownCells() != 1 || a.symbol != "SOLUSDT" || a.set.Workspaces[1].Layout != "2h" {
		t.Fatalf("new layout %q, %d charts of %s", a.set.Workspace, a.shownCells(), a.symbol)
	}
	shot(t, tt, "ws-menu")
	do("删除布局 新的", "", "早盘", "晚盘")
	if a.set.Workspace != "" {
		t.Fatalf("deleted, the charts are still %q", a.set.Workspace)
	}
}

// Settings that fail to save say so on the chart till they do.
func TestSaveFailureShows(t *testing.T) {
	a := testApp()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	os.WriteFile(blocker, nil, 0o644)
	a.file = filepath.Join(blocker, "settings.json") // its folder is a file
	tt := newTester(a, true)
	a.save()
	tt.Frame()
	shot(t, tt, "save-failed")
	if a.saveErr == "" || !tt.HasText("设置没存上") {
		t.Fatalf("a failed save shows nothing: %q", a.saveErr)
	}
	a.file = filepath.Join(dir, "settings.json")
	a.save()
	tt.Frame()
	if a.saveErr != "" || tt.HasText("设置没存上") {
		t.Fatal("the notice stays after the settings saved")
	}
}
