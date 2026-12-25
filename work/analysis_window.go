package main

import (
	"candle/lang"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func analysisPanelWindowTitle(kind string) string {
	switch kind {
	case "chan":
		return "缠论价位面板"
	case "wave":
		return "波浪面板"
	default:
		return ""
	}
}

func (a *application) syncAnalysisPanelWindows() {
	a.syncPanel("chan", lang.T(analysisPanelWindowTitle("chan")), max(400, int(a.chanPriceWidth())), 640,
		a.set.ChanPricePane && a.set.ChanPriceWindow, func() { a.setChanPricePane(false) })
	a.syncPanel("wave", lang.T(analysisPanelWindowTitle("wave")), max(400, int(a.waveDockWidth())), 640,
		a.set.WavePane && a.set.WavePaneWindow, func() { a.setWavePane(false) })
}

func (a *application) renderAnalysisPanelWindow(kind string, t *ui.Theme, k palette) bool {
	switch kind {
	case "chan":
		a.on(a.activeCell(), func() { a.chanPricePanel(t, k) })
	case "wave":
		a.on(a.activeCell(), func() { a.waveDockPanel(t, k) })
	default:
		return false
	}
	return true
}

func (a *application) analysisPanelWindowButton(t *ui.Theme, k palette, kind string, separate bool, window *bool) {
	label, icon := "移到新窗口", windowIcon
	if separate {
		label, icon = "放回主窗口", dockIcon
	}
	tip := lang.T(analysisPanelWindowTitle(kind)) + " · " + lang.T(label)
	ui.ButtonBase().Key(kind+"-analysis-window").Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(k.hover))).Label(tip).Tooltip(tip).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(t.TextMuted))
	}).OnClick(func() {
		*window = !separate
		a.save()
	})
}
