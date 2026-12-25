package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The levels dock uses the same non-modal layout as the order book and GEX.
// It has an independent open state and owns no analysis state; the active
// cell and its existing Chan series remain authoritative. The chart Levels
// button changes callouts and the dock together; the header close changes
// only the dock, not the indicator parameter.
const (
	chanPriceMinW = orderBookWidth
	chanPriceMaxW = 640
)

// Reserve the chart's minimum width and room for the other visible panels.
// When the window is too narrow for all of them, keep the Chan minimum;
// a temporary size constraint must not overwrite the saved preference.
func (a *application) chanPriceMaxWidth() float32 {
	if a.winW <= 0 {
		return chanPriceMaxW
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
	if a.waveRightDock() {
		room -= waveDockMinW
	}
	if a.set.Chart.Watchlist == "" {
		if a.set.Chart.WatchFolded {
			room -= watchFoldW
		} else {
			room -= watchMinW
		}
	}
	return min(chanPriceMaxW, max(room, chanPriceMinW))
}

func (a *application) chanPriceWidth() float32 {
	w := float32(a.set.ChanPriceW)
	if w <= 0 {
		w = orderBookWidth
	}
	return min(max(w, chanPriceMinW), a.chanPriceMaxWidth())
}

func (a *application) toggleChanPricePane() {
	a.setChanPricePane(!a.set.ChanPricePane)
	a.save()
}

func (a *application) setChanPricePane(open bool) {
	a.set.ChanPricePane = open
	if !open {
		a.set.ChanPriceWindow = false
		a.stopChanMonitor()
	}
}

func (a *application) chanPricePanel(t *ui.Theme, k palette) {
	separate, bottom := a.set.ChanPriceWindow, a.set.ChanPriceBottom
	var w *ui.Signal[float32]
	panel := ui.Column().Key("chan-price-panel").Style(s.NoShrink(true), s.Background(k.bg), s.BorderColor(k.line))
	if separate {
		panel.Style(s.Width(s.Fill), s.Height(s.Fill))
	} else if bottom {
		panel.Style(s.Width(s.Fill), s.Height(modelValue(a, func() float32 { return a.analysisDockHeight("chan") })), s.BorderWidth(1, 0, 0, 0))
	} else {
		w = modelValue(a, a.chanPriceWidth)
		panel.Style(s.Width(w), s.Height(s.Fill), s.BorderWidth(0, 0, 0, 1))
	}
	panel.
		Label(lang.T("缠论价位面板")).Children(func() {
		ui.Row().Key("chan-price-header").Style(s.Width(s.Fill), s.Height(36), s.NoShrink(true), s.Padding(0, 8, 0, 12), s.Gap(6), s.Align(s.Center), s.BorderColor(k.line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			if !separate {
				ui.Text(lang.T("缠论价位面板")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(t.Text), s.NoShrink(true), s.SingleLine(true))
			}
			ui.Text(modelValue(a, func() string { return a.orderBookSymbolName(a.symbol) })).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if !separate {
				a.analysisDockPositionButton(t, k, "chan", bottom)
			}
			a.analysisPanelWindowButton(t, k, "chan", separate, &a.set.ChanPriceWindow)
			cls := ui.ButtonBase().Key("chan-price-close").Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4), s.Cursor(s.CursorPointer)).Label(lang.T("关闭缠论价位面板")).Tooltip(lang.T("关闭缠论价位面板"))
			cls.Style(s.Hover(s.Background(k.hover)))
			cls.Children(func() {
				ui.Icon(clearIcon).Style(s.Width(12), s.Height(12), s.TextColor(t.TextMuted))
			})
			cls.OnClick(func() {
				a.toggleChanPricePane()
			})
		})
		type content struct {
			cell *cell
			show bool
			page string
		}
		state := modelValue(a, func() content { return content{a.activeCell(), a.hasVisibleChanIndicator(), a.chanWorkspacePage.key()} })
		ui.DynamicOn(state.Get, func(current content) {
			a.on(current.cell, func() {
				if !current.show {
					ui.Column().Key("chan-price-empty").Style(s.Grow(1), s.Width(s.Fill), s.Padding(24, 18), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(lang.T("请为当前图表启用缠论指标")).Style(s.FontSize(12.5), s.TextColor(t.TextMuted), s.TextAlign(s.Center))
					})
				} else {
					a.watchChanWorkspaceTabs(t, k)
					// Per-page scroll identity avoids carrying a deep scroll offset into
					// another page. The selected tab never owns the analysis state.
					ui.ScrollView().Key("chan-price-scroll-"+a.chanWorkspacePage.key()).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
						a.liveAnalysisBody(current.cell, func(onPress func(bool)) {
							a.on(current.cell, func() { a.watchChanDetail(t, k, false, onPress) })
						})
					})
				}
			})
		})

		if separate {
			return
		}
		if bottom {
			a.analysisDockSplitter(k, "chan")
		} else {
			grip := analysisSideSplitter(k, "chan-price-splitter", "拖动调整缠论价位面板的宽度")
			onHandleDrag(grip, func(dx, _ float32) {
				a.set.ChanPriceW = float64(min(max(w.Peek()-dx, chanPriceMinW), a.chanPriceMaxWidth()))
				a.publishUI()
			}, a.save, nil)
		}
	})
}
