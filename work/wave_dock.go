package main

import (
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

const (
	waveDockMinW = orderBookWidth
	waveDockDefaultW = 320
	waveDockMaxW = 640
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
	a.set.WavePane = !a.set.WavePane
	a.save()
}

// The dock is only a view of the active cell's existing series. Opening or
// closing it never changes indicator visibility, parameters or analysis.
func (a *application) waveDockPanel(c *ui.Context, t *ui.Theme, k palette) {
	w := a.waveDockWidth()
	bottom := a.set.WavePaneBottom
	panel := ui.Column(c.Key("wave-dock")).Shrink(0).Background(k.bg).BorderColor(k.line)
	if bottom {
		panel.FillWidth().Height(a.analysisDockHeight("wave")).BorderWidth(1, 0, 0, 0)
	} else {
		panel.Width(w).FillHeight().BorderWidth(0, 0, 0, 1)
	}
	panel.
		Label(lang.T("波浪面板")).Children(func() {
		ui.Row(c.Key("wave-dock-header")).FillWidth().Height(36).Shrink(0).Padding(0, 8, 0, 12).Gap(6).
			AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.line).Children(func() {
			ui.Text(c, lang.T("波浪面板")).FontSize(13).FontWeight(600).TextColor(t.Text).Shrink(0).SingleLine()
			ui.Text(c, a.orderBookSymbolName(a.symbol)).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			a.analysisDockPositionButton(c, t, k, "wave", bottom)
			cls := ui.ButtonBase(c.Key("wave-dock-close")).Size(24, 24).Shrink(0).Center().Radius(4).
				Cursor(ui.CursorPointer).Label(lang.T("关闭波浪面板")).Tooltip(lang.T("关闭波浪面板"))
			if cls.Hovered() {
				cls.Background(k.hover)
			}
			cls.Children(func() { ui.Icon(c, clearIcon).Size(12, 12).TextColor(t.TextMuted) })
			if cls.Clicked() {
				a.toggleWavePane()
				c.Invalidate()
			}
		})
		if a.activeWaveIndicator() == nil {
			ui.Column(c.Key("wave-dock-empty")).Grow(1).FillWidth().Padding(24, 18).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, lang.T("请为当前图表启用波浪指标")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			a.watchWaveWorkspaceTabs(c,t,k)
			ui.Scroll(c.Key("wave-dock-scroll-"+a.waveWorkspacePage.key())).Grow(1).FillWidth().MinHeight(0).Children(func() {
				a.watchWaveDetail(c, t, k, false)
			})
		}
		if bottom {
			a.analysisDockSplitter(c, k, "wave")
		} else {
			grip := ui.Box(c.Key("wave-dock-splitter")).Absolute().Left(0).Top(0).Bottom(0).Width(5).Cursor(ui.CursorResizeColumn).
				Label(lang.T("拖动调整波浪面板的宽度"))
			if grip.Hovered() || grip.Dragging() {
				grip.Children(func() { ui.Box(c).Width(3).FillHeight().Background(k.accent.Alpha(0.6)) })
			}
			if dx, _, ok := grip.Dragged(); ok && dx != 0 {
				a.set.WavePaneW = float64(min(max(w-dx, waveDockMinW), a.waveDockMaxWidth()))
				c.Invalidate()
			}
			if _, _, ended := grip.DragEnded(); ended {
				a.save()
			}
		}
	})
}
