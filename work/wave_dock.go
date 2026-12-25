package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

const (
	waveDockMinW     = orderBookWidth
	waveDockDefaultW = 320
	waveDockMaxW     = 640
)

// Chan reserves Wave's minimum; Wave reserves Chan's effective width.
// The order is deterministic and avoids recursively computing dock widths.
func (a *application) waveDockMaxWidth() float32 {
	if a.winW <= 0 {
		return waveDockMaxW
	}
	room := a.winW - chartMinW
	if a.set.DrawTools {
		room -= toolsW
	}
	if a.set.OrderBook {
		room -= orderBookWidth
	}
	if a.set.GEX {
		room -= gexWidth
	}
	if a.chanRightDock() {
		room -= a.chanPriceWidth()
	}
	if a.set.Chart.Watchlist == "" {
		if a.set.Chart.WatchFolded {
			room -= watchFoldW
		} else {
			room -= watchMinW
		}
	}
	return min(waveDockMaxW, max(room, waveDockMinW))
}

func (a *application) waveDockWidth() float32 {
	w := float32(a.set.WavePaneW)
	if w <= 0 {
		w = waveDockDefaultW
	}
	return min(max(w, waveDockMinW), a.waveDockMaxWidth())
}

func (a *application) toggleWavePane() {
	a.setWavePane(!a.set.WavePane)
	a.save()
}

func (a *application) setWavePane(open bool) {
	a.set.WavePane = open
	if !open {
		a.set.WavePaneWindow = false
	}
}

// The dock is only a view of the active cell's existing series. Opening or
// closing it never changes indicator visibility, parameters or analysis.
func (a *application) waveDockPanel(t *ui.Theme, k palette) {
	separate, bottom := a.set.WavePaneWindow, a.set.WavePaneBottom
	var w *ui.Signal[float32]
	panel := ui.Column().Key("wave-dock").Style(s.NoShrink(true), s.Background(k.bg), s.BorderColor(k.line))
	if separate {
		panel.Style(s.Width(s.Fill), s.Height(s.Fill))
	} else if bottom {
		panel.Style(s.Width(s.Fill), s.Height(modelValue(a, func() float32 { return a.analysisDockHeight("wave") })), s.BorderWidth(1, 0, 0, 0))
	} else {
		w = modelValue(a, a.waveDockWidth)
		panel.Style(s.Width(w), s.Height(s.Fill), s.BorderWidth(0, 0, 0, 1))
	}
	panel.
		Label(lang.T("波浪面板")).Children(func() {
		ui.Row().Key("wave-dock-header").Style(s.Width(s.Fill), s.Height(36), s.NoShrink(true), s.Padding(0, 8, 0, 12), s.Gap(6), s.Align(s.Center), s.BorderColor(k.line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			if !separate {
				ui.Text(lang.T("波浪面板")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(t.Text), s.NoShrink(true), s.SingleLine(true))
			}
			ui.Text(modelValue(a, func() string { return a.orderBookSymbolName(a.symbol) })).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if !separate {
				a.analysisDockPositionButton(t, k, "wave", bottom)
			}
			a.analysisPanelWindowButton(t, k, "wave", separate, &a.set.WavePaneWindow)
			cls := ui.ButtonBase().Key("wave-dock-close").Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4), s.Cursor(s.CursorPointer)).Label(lang.T("关闭波浪面板")).Tooltip(lang.T("关闭波浪面板"))
			cls.Style(s.Hover(s.Background(k.hover)))
			cls.Children(func() {
				ui.Icon(clearIcon).Style(s.Width(12), s.Height(12), s.TextColor(t.TextMuted))
			})
			cls.OnClick(func() {
				a.toggleWavePane()
			})
		})
		type content struct {
			cell *cell
			show bool
			page string
		}
		state := modelValue(a, func() content {
			return content{a.activeCell(), a.activeWaveIndicator() != nil, a.waveWorkspacePage.key()}
		})
		ui.DynamicOn(state.Get, func(current content) {
			a.on(current.cell, func() {
				if !current.show {
					ui.Column().Key("wave-dock-empty").Style(s.Grow(1), s.Width(s.Fill), s.Padding(24, 18), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(lang.T("请为当前图表启用波浪指标")).Style(s.FontSize(12.5), s.TextColor(t.TextMuted), s.TextAlign(s.Center))
					})
				} else {
					a.watchWaveWorkspaceTabs(t, k)
					ui.ScrollView().Key("wave-dock-scroll-"+a.waveWorkspacePage.key()).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
						a.liveAnalysisBody(current.cell, func(onPress func(bool)) {
							a.on(current.cell, func() { a.watchWaveDetail(t, k, false, onPress) })
						})
					})
				}
			})
		})

		if separate {
			return
		}
		if bottom {
			a.analysisDockSplitter(k, "wave")
		} else {
			grip := analysisSideSplitter(k, "wave-dock-splitter", "拖动调整波浪面板的宽度")
			onHandleDrag(grip, func(dx, _ float32) {
				a.set.WavePaneW = float64(min(max(w.Peek()-dx, waveDockMinW), a.waveDockMaxWidth()))
				a.publishUI()
			}, a.save, nil)
		}
	})
}
