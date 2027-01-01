package main

import (
	"fmt"
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func gexAmount(v float64) string {
	if v == 0 {
		return "0"
	}
	return gexMoney(v)
}

func (a *application) gexScenarioTabs(t *ui.Theme, k palette) {
	ui.Row().Key("gex-scenario-tabs").Style(s.Width(s.Fill), s.Padding(4, 10), s.Gap(5), s.NoShrink(true)).Children(func() {
		for i, name := range []string{lang.T("行权价分布"), lang.T("Gamma 情景")} {
			selected := a.gex.scenarioTab == (i == 1)
			b := ui.ButtonBase().Label(name).Key(fmt.Sprintf("gex-scenario-tab-%d", i)).Style(s.Grow(1), s.Height(24), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			ink := t.TextMuted
			if selected {
				b.Style(s.Background(k.chosen))
				ink = k.accent
			}
			b.Children(func() { ui.Text(name).Style(s.FontSize(11), s.TextColor(ink)) })
			b.OnClick(func() { a.gex.scenarioTab = i == 1; a.publishUI() })
		}
	})
}

func (a *application) gexScenarioPanel(t *ui.Theme, k palette, r gexReport) {
	sc := r.scenarios[a.gex.scenarioGroup]
	ui.ScrollView().Key("gex-scenario-scroll").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(7)).Children(func() {
			ui.Text(lang.T("到期分组")).Style(s.FontSize(11), s.TextColor(t.TextMuted))
			names := append([]string{lang.T("全部")}, gexBucketNames[:]...)
			ui.Row().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for i, name := range names {
					label := name
					if i == 0 {
						label = lang.T("全部到期")
					}
					b := ui.ButtonBase().Key("gex-group-"+strconv.Itoa(i)).Label(label).Style(s.Grow(1), s.Height(24), s.Radius(3), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
					ink := t.TextMuted
					if i == a.gex.scenarioGroup {
						b.Style(s.Background(k.chosen))
						ink = k.accent
					}
					b.Children(func() { ui.Text(name).Style(s.FontSize(10), s.TextColor(ink), s.SingleLine(true)) })
					b.OnClick(func() { a.gex.scenarioGroup = i; a.publishUI() })
				}
			})
			ui.Text(lang.F("有效期权 %d · 已到期排除 %d · 不足一小时 %d", sc.count, r.settled, sc.floored)).Style(s.FontSize(11), s.TextColor(t.TextMuted))
			if sc.count == 0 {
				ui.Text(lang.T("此到期分组没有期权")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				return
			}
			line := func(name, value string, ink s.Color) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(name).Style(s.FontSize(11), s.Grow(1), s.TextColor(t.TextMuted))
					ui.Text(value).Style(s.FontSize(11.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true))
				})
			}
			line(lang.T("情景基准价格"), a.commaPrice(a.symbol, r.spot), t.Text)
			base := sc.profile[gexSteps/2].gexExposure
			line(lang.T("净 Gamma（百万美元 / 1%）"), gexAmount(base.net), gexInk(base.net, k))
			line(lang.T("总绝对 Gamma（百万美元 / 1%）"), gexAmount(base.gross), t.Text)
			ui.Box().Key("gex-profile").Label(lang.T("Gamma 情景曲线")).Style(s.Width(s.Fill), s.Height(170), s.NoShrink(true)).Draw(func(p *ui.Painter, rect ui.Rect) {
				drawGEXScenario(p, rect, k, sc.profile, r.spot)
			})
			ui.Text(lang.T("横轴：相对基准价格变化；纵轴：净 Gamma（百万美元 / 1%）")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
			ui.Text(lang.T("采样零 Gamma 交叉（±30%）")).Style(s.FontWeight(600), s.FontSize(12), s.TextColor(t.Text))
			if len(sc.crossings) == 0 {
				ui.Text(lang.T("±30% 内没有")).Style(s.FontSize(11), s.TextColor(t.TextMuted))
			}
			for _, c := range sc.crossings {
				dir, ink := lang.T("负 → 正"), k.up
				if !c.rising {
					dir, ink = lang.T("正 → 负"), k.down
				}
				line(dir, a.commaPrice(a.symbol, c.price)+"  "+pctText((c.price/r.spot-1)*100, 1), ink)
			}
			ui.Text(lang.T("现价 IV 敏感性（相对变化）")).Style(s.FontWeight(600), s.FontSize(12), s.TextColor(t.Text))
			line("IV −10%", gexAmount(sc.ivDown), gexInk(sc.ivDown, k))
			line("IV +10%", gexAmount(sc.ivUp), gexInk(sc.ivUp, k))
			ui.Text(lang.T("固定持仓量及标记 IV，使用零利率模型；存续期至少一小时。已到期合约不计入。每 0.25% 价格步长采样，可能遗漏更窄的交叉。情景并非预测；IV 变化为相对比例。行权价表使用各到期标的价格。")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
		})
	})
}

// drawGEXScenario shows net exposures only: a zero baseline and the current
// reference price make sign and distance from spot unambiguous.
func drawGEXScenario(p *ui.Painter, r ui.Rect, k palette, pts []gexPoint, spot float64) {
	if len(pts) < 2 || r.W < 100 || r.H < 50 {
		return
	}
	left, right, top, bottom := r.X+50, r.X+r.W-18, r.Y+10, r.Y+r.H-20
	lo, hi := 0.0, 0.0
	for _, pt := range pts {
		lo, hi = min(lo, pt.net), max(hi, pt.net)
	}
	pad := max((hi-lo)*.1, 1)
	lo, hi = lo-pad, hi+pad
	x := func(price float64) float32 { return left + float32((price/spot-1+gexReach)/(2*gexReach))*(right-left) }
	y := func(net float64) float32 { return bottom - float32((net-lo)/(hi-lo))*(bottom-top) }
	for _, v := range []float64{lo, 0, hi} {
		yy := y(v)
		p.Line(left, yy, right, yy, 1, k.grid)
		label(p, left-4, yy, span(gexAmount(v), 10, k.muted, 400), alignEnd)
	}
	p.Line(x(spot), top, x(spot), bottom, 1, k.muted.Alpha(.6))
	for _, pct := range []float64{-gexReach, 0, gexReach} {
		label(p, x(spot*(1+pct)), bottom+10, span(lang.Signed(fmt.Sprintf("%+.0f%%", pct*100)), 10, k.muted, 400), alignCenter)
	}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		col := gexInk(b.net, k)
		if math.Signbit(a.net) != math.Signbit(b.net) && a.net != 0 && b.net != 0 {
			cross := a.price + (b.price-a.price)*(-a.net)/(b.net-a.net)
			p.Line(x(a.price), y(a.net), x(cross), y(0), 1.5, gexInk(a.net, k))
			p.Line(x(cross), y(0), x(b.price), y(b.net), 1.5, col)
		} else {
			p.Line(x(a.price), y(a.net), x(b.price), y(b.net), 1.5, col)
		}
	}
}
