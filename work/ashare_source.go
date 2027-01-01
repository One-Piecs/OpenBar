package main

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

const ashareSourcePriorityTip = "自动模式且启用长桥时，依次尝试长桥、通达信、东方财富和腾讯行情。复权 K 线跳过通达信。"

var ashareSourceOptions = []option{
	{string(market.AShareAuto), "自动"},
	{string(market.AShareEastmoney), "东方财富"},
	{string(market.AShareTencent), "腾讯行情"},
	{string(market.AShareTDX), "通达信"},
}

func (a *application) tdxPrices(sym string) bool {
	return market.IsAShare(sym) && a.east.AShareSource == market.AShareTDX
}

var adjustmentOptions = []option{
	{string(market.AdjustmentForward), "前复权"},
	{string(market.AdjustmentBackward), "后复权"},
	{string(market.AdjustmentNone), "不复权"},
}

func (a *application) priceAdjustment(sym, interval string) market.PriceAdjustment {
	iv, _ := market.ParseInterval(interval)
	e := a.east
	e.Adjustment = a.set.Adjustment
	return e.EffectiveAdjustment(sym, iv)
}

func (a *application) barPricesAreQuotes(sym, interval string) bool {
	return !market.IsEastmoney(sym) || a.priceAdjustment(sym, interval) == market.AdjustmentNone
}

func (a *application) chooseAdjustment(value market.PriceAdjustment) {
	value = value.Normalized()
	if a.set.Adjustment == value {
		return
	}
	a.set.Adjustment, a.east.Adjustment = value, value
	a.save()
	for _, cl := range a.allCells() {
		if market.IsEastmoney(cl.symbol) || slices.ContainsFunc(cl.compares, func(c *compareSeries) bool { return market.IsEastmoney(c.Symbol) }) {
			a.on(cl, func() { a.open(cl.symbol, cl.interval) })
		}
	}
}

func (a *application) applyAShareSource(source market.AShareSource) {
	a.set.AShareSource = source.Normalized()
	if a.east.AShareSource == a.set.AShareSource {
		return
	}
	a.east.AShareSource = a.set.AShareSource
	a.reloadMarkets(market.IsAShare)
}

// reloadMarkets asks again for the quotes and the charts of the markets in,
// whose source has changed.
func (a *application) reloadMarkets(in func(sym string) bool) {
	for sym := range a.quotes {
		if in(sym) {
			delete(a.quotes, sym)
		}
	}
	a.watchQuotes()
	for _, cl := range a.allCells() {
		if in(cl.symbol) || slices.ContainsFunc(cl.compares, func(c *compareSeries) bool { return in(c.Symbol) }) {
			a.on(cl, func() { a.open(cl.symbol, cl.interval) })
		}
	}
}

func (a *application) priceControls() {
	width, extra, outerPad := float32(84), float32(64), float32(6)
	compact := a.bar.fold >= foldTheme
	if compact {
		// 12 for button padding, 10 for its arrow, 4 for its gap,
		// and 4 for border and rounding.
		extra, outerPad = 30, 2
	}
	for _, o := range adjustmentOptions {
		width = max(width, ui.Current().ShapeText(lang.T(o.label), s.Of(s.FontSize(12)), 0).Width+extra)
	}
	in, _ := market.InstrumentOf(a.symbol)
	off := a.intervalMs() < 86_400_000 || in.Index || a.tdxPrices(a.symbol)
	tip := lang.T("复权仅影响图表；报价、涨跌幅和交易价格仍使用不复权行情。切换复权后，已有画线不会自动换算。")
	if off {
		tip = lang.T("分钟、小时和指数不复权；通达信仅提供不复权数据")
	}
	ui.Row().Style(s.NoShrink(true), s.Padding(0, outerPad), s.Align(s.Center)).Children(func() {
		b := a.dropdown("复权方式", adjustmentOptions, string(a.priceAdjustment(a.symbol, a.interval)), func(v string) {
			a.chooseAdjustment(market.PriceAdjustment(v))
		}).Style(s.Width(width), s.MinWidth(0), s.Height(28), s.FontSize(12), s.NoShrink(true)).Disabled(off).Tooltip(tip)
		if compact {
			b.Style(s.Padding(0, 6), s.Gap(4))
		}
	})
}
