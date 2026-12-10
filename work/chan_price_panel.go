package main

import (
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

func (a *application) chanPriceSplitter(c *ui.Context, k palette, w float32) {
	grip := ui.Box(c.Key("chan-price-splitter")).Absolute().Left(0).Top(0).Bottom(0).Width(5).Cursor(ui.CursorResizeColumn).
		Label(lang.T("拖动调整缠论价位面板的宽度"))
	if grip.Hovered() || grip.Dragging() {
		grip.Children(func() { ui.Box(c).Width(3).FillHeight().Background(k.accent.Alpha(0.6)) })
	}
	if dx, _, ok := grip.Dragged(); ok && dx != 0 {
		a.set.ChanPriceW = float64(min(max(w-dx, chanPriceMinW), a.chanPriceMaxWidth()))
		c.Invalidate()
	}
	if _, _, ended := grip.DragEnded(); ended {
		a.save()
	}
}

func (a *application) toggleChanPricePane() {
	a.set.ChanPricePane = !a.set.ChanPricePane
	if !a.set.ChanPricePane { a.stopChanMonitor() }
	a.save()
}

func (a *application) chanPricePanel(c *ui.Context, t *ui.Theme, k palette) {
	w := a.chanPriceWidth()
	bottom := a.set.ChanPriceBottom
	panel := ui.Column(c.Key("chan-price-panel")).Shrink(0).Background(k.bg).BorderColor(k.line)
	if bottom {
		panel.FillWidth().Height(a.analysisDockHeight("chan")).BorderWidth(1, 0, 0, 0)
	} else {
		panel.Width(w).FillHeight().BorderWidth(0, 0, 0, 1)
	}
	panel.
		Label(lang.T("缠论价位面板")).Children(func() {
		ui.Row(c.Key("chan-price-header")).FillWidth().Height(36).Shrink(0).Padding(0, 8, 0, 12).Gap(6).
			AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.line).Children(func() {
			ui.Text(c, lang.T("缠论价位面板")).FontSize(13).FontWeight(600).TextColor(t.Text).Shrink(0).SingleLine()
			ui.Text(c, a.orderBookSymbolName(a.symbol)).FontSize(11.5).TextColor(t.TextMuted).
				Grow(1).MinWidth(0).SingleLine()
			a.analysisDockPositionButton(c, t, k, "chan", bottom)
			cls := ui.ButtonBase(c.Key("chan-price-close")).Size(24, 24).Shrink(0).Center().Radius(4).
				Cursor(ui.CursorPointer).Label(lang.T("关闭缠论价位面板")).Tooltip(lang.T("关闭缠论价位面板"))
			if cls.Hovered() {
				cls.Background(k.hover)
			}
			cls.Children(func() { ui.Icon(c, clearIcon).Size(12, 12).TextColor(t.TextMuted) })
			if cls.Clicked() {
				a.toggleChanPricePane()
				c.Invalidate()
			}
		})
		if !a.hasVisibleChanIndicator() {
			a.stopChanMonitor()
			ui.Column(c.Key("chan-price-empty")).Grow(1).FillWidth().Padding(24, 18).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, lang.T("请为当前图表启用缠论指标")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			a.watchChanWorkspaceTabs(c,t,k)
			// Per-page scroll identity avoids carrying a deep scroll offset into
			// another page. The selected tab never owns the analysis state.
			ui.Scroll(c.Key("chan-price-scroll-"+a.chanWorkspacePage.key())).Grow(1).FillWidth().MinHeight(0).Children(func() {
				a.watchChanDetail(c, t, k, false)
			})
			// Drive the existing monitor once per visible dock frame, even
			// when its controls are on a different page.
			a.tickChanMonitor(c)
		}
		if bottom {
			a.analysisDockSplitter(c, k, "chan")
		} else {
			a.chanPriceSplitter(c, k, w)
		}
	})
}
