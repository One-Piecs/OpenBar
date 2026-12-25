package main

import (
	"path/filepath"
	"testing"

	"candle/lang"

	"github.com/egoist/mygo/ui"
)

func TestAnalysisPanelsMoveBetweenDockAndWindow(t *testing.T) {
	for _, language := range []string{"zh-CN", "en"} {
		t.Run(language, func(t *testing.T) {
			lang.Set(language)
			t.Cleanup(func() { lang.Set("") })
			set := defaultSettings()
			set.ChanPricePane, set.ChanPriceBottom, set.WavePane = true, true, true
			a, main, opened := windowsApp(t, set)
			a.file = filepath.Join(t.TempDir(), "settings.json")
			chanTitle, waveTitle := lang.T("缠论价位面板"), lang.T("波浪面板")
			move, dock := " · "+lang.T("移到新窗口"), " · "+lang.T("放回主窗口")

			click(t, main, chanTitle+move)
			click(t, main, waveTitle+move)
			chanWin, waveWin := opened["chan"], opened["wave"]
			if chanWin == nil || waveWin == nil || len(a.panels) != 2 || a.chanBottomDock() || a.waveRightDock() {
				t.Fatal("both analysis panels should have independent windows and release their dock space")
			}
			if _, ok := main.Find(chanTitle + move); ok {
				t.Fatal("detached Chan panel still has a main window header")
			}
			if _, ok := main.Find(waveTitle + move); ok {
				t.Fatal("detached Wave panel still has a main window header")
			}

			saved := loadSettings(a.file)
			restored, _, restoredWindows := windowsApp(t, saved)
			restored.syncPanels()
			if !saved.ChanPriceBottom || saved.WavePaneBottom || restoredWindows["chan"] == nil || restoredWindows["wave"] == nil {
				t.Fatal("reopening the application lost a detached panel or the previously saved dock locations")
			}

			if err := chanWin.Click(chanTitle + dock); err != nil {
				t.Fatal(err)
			}
			main.Frame()
			main.Frame()
			if !chanWin.closed || !a.chanBottomDock() || waveWin.closed || len(a.panels) != 1 {
				t.Fatal("docking Chan back changed Wave or did not restore the bottom dock")
			}
			if _, ok := main.Find(chanTitle + move); !ok {
				t.Fatal("the returned Chan panel is missing from the main window")
			}

			if err := waveWin.Click(waveTitle + dock); err != nil {
				t.Fatal(err)
			}
			main.Frame()
			main.Frame()
			if !waveWin.closed || !a.waveRightDock() || len(a.panels) != 0 {
				t.Fatal("docking Wave back did not restore the right dock")
			}
			click(t, main, chanTitle+move)
			click(t, main, waveTitle+move)
			opened["chan"].Destroy()
			if a.set.ChanPricePane || a.set.ChanPriceWindow || opened["wave"].closed || len(a.panels) != 1 {
				t.Fatal("closing the native Chan window affected Wave or left Chan open")
			}
			a.toggleChanPricePane()
			if !a.chanBottomDock() {
				t.Fatal("reopening Chan after closing its native window did not restore the bottom dock")
			}
			opened["wave"].Destroy()
			saved = loadSettings(a.file)
			if saved.WavePane || saved.WavePaneWindow || saved.WavePaneBottom || !saved.ChanPricePane {
				t.Fatal("closing the native Wave window did not save the closed state independently")
			}
			a.toggleWavePane()
			main.Frame()
			main.Frame()
			if !a.waveRightDock() || len(a.panels) != 0 {
				t.Fatal("reopening Wave after closing its native window did not restore the right dock")
			}
		})
	}
}

func TestAnalysisPanelWindowsFollowFrontChart(t *testing.T) {
	set := defaultSettings()
	set.ChanPricePane, set.ChanPriceWindow, set.WavePane, set.WavePaneWindow = true, true, true, true
	a, main, opened := windowsApp(t, set)
	addIndicators := func() {
		for _, key := range []string{forkChanKind, "wave"} {
			kind, _ := kindOf(key)
			a.addIndicator(kind)
		}
	}
	addIndicators()
	a.syncPanels()
	chanWin, waveWin := opened["chan"], opened["wave"]
	mainCell := a.activeCell()

	a.openChartInWindow(mainCell)
	chartWin, other := opened["chart-1"], a.windows[1]
	otherCell := other.cells[0]
	a.in(other, func() {
		a.openSynced("ETHUSDT", "1h")
		fill(a, otherCell)
		a.save()
	})
	chartWin.Focus()
	chartWin.Frame()
	for _, win := range []*testWindow{chanWin, waveWin} {
		win.Frame()
		if !win.HasText(a.orderBookSymbolName("ETHUSDT")) {
			t.Fatalf("%s did not follow the activated chart", win.title)
		}
	}

	click(t, chanWin.Tester, "结构")
	click(t, waveWin.Tester, "推演")
	if otherCell.chanWorkspacePage != chanWorkspaceStructure || otherCell.waveWorkspacePage != waveWorkspaceScenario {
		t.Fatal("analysis window actions did not affect the active detached chart")
	}
	if mainCell.chanWorkspacePage != chanWorkspaceOverview || mainCell.waveWorkspacePage != waveWorkspaceOverview {
		t.Fatal("analysis window actions affected the main chart")
	}

	a.activate(a.mainWindow())
	main.Frame()
	for _, win := range []*testWindow{chanWin, waveWin} {
		win.Frame()
		if !win.HasText(a.orderBookSymbolName("BTCUSDT")) || win.HasText(a.orderBookSymbolName("ETHUSDT")) {
			t.Fatalf("%s did not return to the main chart", win.title)
		}
	}
}

func TestAnalysisPanelsRenderBeforeMainWindow(t *testing.T) {
	a := withIndicators(forkChanKind, "wave")
	a.set.ChanPricePane, a.set.ChanPriceWindow, a.set.WavePane, a.set.WavePaneWindow = true, true, true, true
	a.panels = []*panelWindow{{kind: "chan"}, {kind: "wave"}}
	for _, panel := range a.panels {
		tt := ui.NewTester(func() { a.renderPanel(panel) }, 400, 640)
		tt.Frame()
		if _, ok := tt.Find("结构"); !ok {
			t.Fatalf("%s analysis did not render before the main window", panel.kind)
		}
		tt.Close()
	}
}
