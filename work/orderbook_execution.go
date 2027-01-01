package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

type executionState struct {
	Open bool
	Book market.OrderBook
	Qty  string
}

func (a *application) openExecutionEstimate() {
	book := a.ob.Book
	if !a.set.OrderBook || a.ob.Loading || a.ob.Err != "" || book.UpdatedAt <= 0 || book.Symbol != a.symbol || a.ob.Symbol != a.symbol {
		return
	}
	book.Bids, book.Asks = slices.Clone(book.Bids), slices.Clone(book.Asks)
	a.execution = executionState{Open: true, Book: book, Qty: "1"}
	a.publishUI()
}

func (a *application) executionDialog(t *ui.Theme, k palette) {
	d := &a.execution
	if !d.Open {
		return
	}
	shut := func() { d.Open = false; a.publishUI() }
	dialogBase(&d.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.45)))
		panel.Style(s.Width(440), s.Radius(10), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Label(lang.T("执行价格估算"))
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			dialogHeader(t, k, "执行价格估算", "关闭执行价格估算", shut)
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 20, 20, 20), s.Gap(10)).Children(func() {
				ui.Text(a.orderBookSymbolName(d.Book.Symbol)+" · "+lang.F("快照 %s UTC", time.UnixMilli(d.Book.UpdatedAt).UTC().Format("2006-01-02 15:04:05"))).
					Style(s.FontSize(12), s.TextColor(t.TextMuted))
				base, _ := a.names(d.Book.Symbol)
				ui.Text(lang.T("基础资产数量")+" ("+base+")").Style(s.FontSize(12), s.TextColor(t.TextMuted))
				qty := ui.NewSignal(d.Qty)
				ui.TextInput(qty).Key("execution-qty").Label(lang.T("基础资产数量")).Style(s.Width(s.Fill), s.Height(34), s.FontFeatures("tnum"), s.Background(k.field)).
					OnChange(func() { d.Qty = qty.Peek() })
				ui.DynamicOn(qty.Get, func(v string) {
					q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
					if err != nil || !(q > 0) || math.IsInf(q, 0) {
						ui.Text(lang.T("请输入大于零的有限数量")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
						return
					}
					buy, bok := d.Book.EstimateExecution(q, true)
					sell, sok := d.Book.EstimateExecution(q, false)
					if !bok || !sok {
						ui.Text(lang.T("盘口缺失、交叉或无效，无法估算")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						executionResult(t, k, buy, "估算买入", k.up)
						executionResult(t, k, sell, "估算卖出", k.down)
					})
				})
				ui.Text(lang.T("仅使用打开时的实时盘口快照（非回放历史）；不含手续费、延迟或订单限制，不保证实际成交。关闭后重新打开可使用新快照。")).
					Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.Width(s.Fill))
			})
		})
	}, shut)
}

func executionResult(t *ui.Theme, k palette, r market.ExecutionEstimate, title string, ink s.Color) {
	num := func(v float64) string { return strconv.FormatFloat(v, 'g', 10, 64) }
	bps := func(v float64) string { return fmt.Sprintf("%.2f", max(0, v)) }
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(10), s.Gap(5), s.Radius(6), s.Background(k.field)).Children(func() {
		ui.Text(lang.T(title)).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(ink))
		for _, v := range []string{
			lang.F("可成交 %s / %s", num(r.Filled), num(r.Requested)),
			lang.F("成交均价 %s", num(r.VWAP)),
			lang.F("相对中间价 %s bps", bps(r.MidBps)),
			lang.F("相对最优价 %s bps", bps(r.TouchBps)),
		} {
			ui.Text(v).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(t.Text), s.Width(s.Fill))
		}
		if !r.Complete {
			ui.Text(lang.T("可见深度不足，仅显示部分成交")).Style(s.FontSize(11.5), s.TextColor(k.accent), s.Width(s.Fill))
		}
	})
}
