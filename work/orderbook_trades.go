package main

import (
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

func (a *application) orderBookLongbridgeTrades(t *ui.Theme, k palette) bool {
	if a.set.HubOff || !market.SupportsLongbridgeDepth(a.symbol) {
		return false
	}
	showTrades := a.ob.longbridge.showTrades
	mode := "depth"
	if showTrades {
		mode = "trades"
	}
	ui.Row().Style(mygostyle.NoShrink(true), mygostyle.Padding(5, 10)).Children(func() {
		tabs := []tradeOption{{"depth", lang.T("买卖盘")}, {"trades", lang.T("逐笔成交")}}
		tradeSegments(t, k, "ob-mode", tabs, mode, false, func(id string) {
			a.ob.longbridge.showTrades = id == "trades"
			a.refreshOrderBook()
			a.publishUI()
		})
	})
	if showTrades {
		a.orderBookLongbridgeStatus(t, k)
		a.orderBookTradeRows(t, k)
	}
	return showTrades
}

func (a *application) orderBookTradeRows(t *ui.Theme, k palette) {
	rows := a.ob.longbridge.trades
	if len(rows) == 0 {
		message := lang.T("暂无逐笔成交")
		switch {
		case a.ob.Loading:
			message = lang.T("正在加载逐笔成交…")
		case a.ob.Err != "":
			message = lang.T("逐笔成交加载失败")
		}
		ui.Column().Style(mygostyle.Grow(1), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Padding(10), mygostyle.Gap(8)).Children(func() {
			ui.Text(message).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted))
			if a.ob.Err != "" {
				ui.Button(lang.T("重试")).Key("ob-trades-retry").OnClick(func() { a.refreshOrderBook() })
			}
		})
		return
	}

	currency := "CNY"
	switch {
	case strings.HasPrefix(a.symbol, "US:"):
		currency = "USD"
	case strings.HasPrefix(a.symbol, "HKEX:"):
		currency = "HKD"
	}
	ui.Row().Style(mygostyle.Height(23), mygostyle.NoShrink(true), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(lang.F("最近 %d 笔", len(rows))).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1))
		ui.Text(currency).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
	})
	orderBookTradeRow(t.TextMuted, t.TextMuted, lang.T("时间"), lang.T("价格"), lang.T("数量"), lang.T("成交额"))
	loc := a.set.Chart.loc()
	ui.ScrollView().Key("ob-trades").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Width(mygostyle.Fill)).Children(func() {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill)).Children(func() {
			for i := len(rows) - 1; i >= 0; i-- {
				trade := rows[i]
				ink := t.Text
				switch trade.Direction {
				case "Up":
					ink = k.upInk
				case "Down":
					ink = k.downInk
				}
				qty := strconv.FormatInt(trade.Volume, 10)
				if trade.Volume >= 1000 {
					qty = formatOrderQty(float64(trade.Volume))
				}
				amount := trade.Price * float64(trade.Volume)
				value := strconv.FormatFloat(amount, 'f', 2, 64)
				if amount >= 1000 {
					value = formatOrderQty(amount)
				}
				orderBookTradeRow(t.TextMuted, ink,
					time.Unix(trade.Time, 0).In(loc).Format("15:04:05"),
					strconv.FormatFloat(trade.Price, 'f', -1, 64), qty, value)
			}
		})
	})
}

func orderBookTradeRow(muted, ink mygostyle.Color, when, price, qty, amount string) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(24), mygostyle.NoShrink(true),
		mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.Gap(4)).Children(func() {
		ui.Text(when).Style(mygostyle.Width(56), mygostyle.NoShrink(true), mygostyle.FontSize(11),
			mygostyle.FontFeatures("tnum"), mygostyle.TextColor(muted), mygostyle.SingleLine(true))
		ui.Text(price).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11),
			mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.TextAlign(mygostyle.End), mygostyle.SingleLine(true))
		ui.Text(qty).Style(mygostyle.Width(49), mygostyle.NoShrink(true), mygostyle.FontSize(11),
			mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.TextAlign(mygostyle.End), mygostyle.SingleLine(true))
		ui.Text(amount).Style(mygostyle.Width(61), mygostyle.NoShrink(true), mygostyle.FontSize(11),
			mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.TextAlign(mygostyle.End), mygostyle.SingleLine(true))
	})
}
