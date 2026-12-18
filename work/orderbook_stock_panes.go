package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

const (
	defaultBookSplit = 0.55
	minBookSplit     = 0.20
)

func (a *application) orderBookPanes(t *ui.Theme, k palette, depth func(stock bool)) {
	type panelState struct {
		symbol           string
		supported, stock bool
	}
	state := modelValue(a, func() panelState {
		return panelState{a.symbol, a.supportsOrderBook(a.symbol), a.longbridgeOrderBook(a.symbol)}
	})
	ui.DynamicOn(state.Get, func(p panelState) {
		panel(ui.Column().Key("orderbook-panel"), k).Style(s.Width(orderBookWidth), s.Height(s.Fill), s.NoShrink(true)).
			Label(lang.T("盘口深度")).Children(func() {
			a.orderBookHeader(t, k)
			switch {
			case !p.supported:
				ui.Column().Key("ob-unsupported").Style(s.Grow(1), s.Width(s.Fill), s.Padding(24, 18), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(orderBookIcon).Style(s.Width(28), s.Height(28), s.TextColor(t.TextMuted.Alpha(0.55)))
					ui.Text(a.orderBookUnavailableText()).
						Style(s.FontSize(12.5), s.TextColor(t.TextMuted), s.TextAlign(s.Center))
				})
			case p.stock:
				a.orderBookStockPanes(t, k, func() { depth(true) })
			default:
				depth(false)
			}
		})
	})
}

func (a *application) orderBookStockPanes(t *ui.Theme, k palette, depth func()) {
	share := modelValue(a, func() float32 {
		ratio := a.set.OrderBookSplit
		if ratio == 0 {
			return defaultBookSplit
		}
		return min(max(ratio, minBookSplit), 1-minBookSplit)
	})
	panes := ui.Column().Key("ob-stock-panes").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	panes.Children(func() {
		orderBookStockPane(t, k, "ob-stock-depth", "买卖盘", share.Get, depth)
		grip := ui.Box().Key("ob-pane-divider").Label(lang.T("拖动调整买卖盘与逐笔成交的高度")).
			Style(s.Width(s.Fill), s.Height(9), s.NoShrink(true), s.Cursor(s.CursorResizeRow), s.Background(k.field))
		grip.Draw(func(p *ui.Painter, r ui.Rect) {
			ink := k.line
			if p.Hovered() || p.Pressed() {
				ink = k.accent
			}
			p.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-1)/2, W: r.W, H: 1}, ink, 0)
			p.Fill(ui.Rect{X: r.X + (r.W-22)/2, Y: r.Y + (r.H-3)/2, W: 22, H: 3}, t.TextMuted, 1.5)
		})
		onHandleDrag(grip, func(_, dy float32) {
			room := panes.Bounds().H - grip.Bounds().H
			if room > 0 && dy != 0 {
				a.set.OrderBookSplit = min(max(share.Peek()+dy/room, minBookSplit), 1-minBookSplit)
				share.Set(a.set.OrderBookSplit)
			}
		}, a.save, nil)
		orderBookStockPane(t, k, "ob-stock-trades", "逐笔成交", func() float32 { return 1 - share.Get() }, func() {
			a.orderBookTrades(t, k)
		})
	})
}

func orderBookStockPane(t *ui.Theme, k palette, key, title string, grow func() float32, content func()) {
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Basis(0), s.Grow(grow), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Padding(0, 10),
			s.BorderColor(k.line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(lang.T(title)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.Text), s.SingleLine(true))
		})
		ui.ScrollView().Key(key+"-scroll").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(content)
		})
	})
}
