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
func (a *application) toggleChanPricePane() {
	a.set.ChanPricePane = !a.set.ChanPricePane
	a.save()
}

func (a *application) chanPricePanel(c *ui.Context, t *ui.Theme, k palette) {
	ui.Column(c.Key("chan-price-panel")).Width(orderBookWidth).FillHeight().Shrink(0).
		Background(k.bg).BorderWidth(0, 0, 0, 1).BorderColor(k.line).
		Label(lang.T("缠论价位面板")).Children(func() {
		ui.Row(c.Key("chan-price-header")).FillWidth().Height(36).Shrink(0).Padding(0, 8, 0, 12).Gap(6).
			AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.line).Children(func() {
			ui.Text(c, lang.T("缠论价位面板")).FontSize(13).FontWeight(600).TextColor(t.Text).Shrink(0).SingleLine()
			ui.Text(c, a.orderBookSymbolName(a.symbol)).FontSize(11.5).TextColor(t.TextMuted).
				Grow(1).MinWidth(0).SingleLine()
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
			ui.Column(c.Key("chan-price-empty")).Grow(1).FillWidth().Padding(24, 18).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, lang.T("请为当前图表启用缠论指标")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
			return
		}
		ui.Scroll(c.Key("chan-price-scroll")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			a.watchChanDetail(c, t, k, false)
		})
	})
}
