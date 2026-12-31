package main

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func (a *application) gexTabs(t *ui.Theme, k palette) {
	ui.Row().Key("options-tabs").Style(s.Width(s.Fill), s.Padding(5, 10), s.Gap(6), s.NoShrink(true)).Children(func() {
		for _, tab := range []struct {
			label string
			vol   bool
		}{{"GEX", false}, {lang.T("隐含波动率"), true}} {
			b := ui.ButtonBase().Key(fmt.Sprintf("options-tab-%t", tab.vol)).Label(tab.label).Style(s.Grow(1), s.Height(26), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			ink := t.TextMuted
			if a.gex.volTab == tab.vol {
				b.Style(s.Background(k.chosen))
				ink = k.accent
			}
			b.Children(func() { ui.Text(tab.label).Style(s.FontSize(12), s.TextColor(ink), s.FontWeight(600)) })
			b.OnClick(func() { a.gex.volTab = tab.vol; a.publishUI() })
		}
	})
}

func volPercent(v float64, ok bool) string {
	if !ok {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}

func volRiskReversal(e volExpiry) string {
	if !e.hasRR {
		return "—"
	}
	return lang.Signed(fmt.Sprintf("%+.1f", math.Round(e.rr25*1000)/10+0))
}

func (a *application) volatilityPanel(t *ui.Theme, k palette) {
	r := a.gex.volatility
	if len(r.expiries) == 0 {
		ui.Text(lang.T("没有有效的波动率报价")).Style(s.Grow(1), s.Padding(12), s.TextColor(t.TextMuted), s.FontSize(12))
		return
	}
	selected := r.expiries[0]
	for _, e := range r.expiries {
		if e.expiry.Equal(a.gex.volExpiry) {
			selected = e
			break
		}
	}
	ui.ScrollView().Key("volatility-scroll").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
			ui.Text(lang.T("波动率微笑")).Style(s.FontWeight(600), s.FontSize(13), s.TextColor(t.Text))
			ui.Text(selected.expiry.Format("2006-01-02 15:04 UTC")+" · "+lang.F("远期 %s", a.commaPrice(a.symbol, selected.forward))).Style(s.TextColor(t.TextMuted), s.FontSize(11))
			var smile []volXY
			for _, p := range selected.points {
				smile = append(smile, volXY{p.k, p.iv})
			}
			ui.Box().Key("vol-smile").Label(lang.T("波动率微笑")).Style(s.Width(s.Fill), s.Height(170), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) { drawVolChart(p, r, k, smile, true) })
			ui.Text(lang.T("横轴：log(K/F)，纵轴：隐含波动率")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("ATM IV  "+volPercent(selected.atm, selected.hasATM)).Style(s.Grow(1), s.FontSize(12), s.TextColor(t.Text))
				ui.Text("25Δ RR  "+volRiskReversal(selected)).Style(s.FontSize(12), s.TextColor(t.Text))
			})
			ui.Text(lang.T("期限结构")).Style(s.FontWeight(600), s.FontSize(13), s.TextColor(t.Text))
			var term []volXY
			for _, e := range r.expiries {
				if e.hasATM {
					term = append(term, volXY{e.days, e.atm})
				}
			}
			if len(term) > 0 {
				ui.Box().Key("vol-term").Label(lang.T("期限结构")).Style(s.Width(s.Fill), s.Height(125), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) { drawVolChart(p, r, k, term, false) })
				ui.Text(lang.T("横轴：剩余天数，纵轴：ATM IV")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(4), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(lang.T("到期日")).Style(s.Grow(1), s.TextColor(t.TextMuted), s.FontSize(11))
				ui.Text("ATM IV").Style(s.Width(66), s.TextAlign(s.End), s.TextColor(t.TextMuted), s.FontSize(11))
				ui.Text("25Δ RR").Style(s.Width(66), s.TextAlign(s.End), s.TextColor(t.TextMuted), s.FontSize(11))
			})
			for _, e := range r.expiries {
				date := e.expiry.Format("2006-01-02 15:04")
				b := ui.ButtonBase().Key("vol-expiry-"+e.expiry.Format(time.RFC3339)).Label(date).Style(s.Width(s.Fill), s.Height(28), s.Padding(4), s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Radius(3), s.Hover(s.Background(k.hover)))
				if e.expiry.Equal(selected.expiry) {
					b.Style(s.Background(k.chosen))
				}
				b.Children(func() {
					ui.Text(date).Style(s.Grow(1), s.TextColor(t.Text), s.FontSize(11), s.SingleLine(true))
					ui.Text(volPercent(e.atm, e.hasATM)).Style(s.Width(66), s.TextAlign(s.End), s.FontSize(11), s.TextColor(t.Text), s.SingleLine(true))
					ui.Text(volRiskReversal(e)).Style(s.Width(66), s.TextAlign(s.End), s.FontSize(11), s.TextColor(t.Text), s.SingleLine(true))
				})
				b.OnClick(func() { a.gex.volExpiry = e.expiry; a.publishUI() })
			}
			ui.Text(lang.T("使用价外期权标记 IV；ATM 为对数价差内插，25Δ RR 为看涨减看跌（波动率百分点、Black 远期 Delta）。缺失数据不外推。")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
		})
	})
}

type volXY struct{ x, y float64 }

// Draw marks on their actual numeric axes. Connecting segments are guides,
// not a fitted volatility surface.
func drawVolChart(p *ui.Painter, r ui.Rect, k palette, points []volXY, smile bool) {
	if len(points) == 0 || r.W < 100 || r.H < 50 {
		return
	}
	left, right, top, bottom := r.X+45, r.X+r.W-16, r.Y+9, r.Y+r.H-19
	xmin, xmax, ymin, ymax := points[0].x, points[0].x, points[0].y, points[0].y
	for _, v := range points {
		xmin = min(xmin, v.x)
		xmax = max(xmax, v.x)
		ymin = min(ymin, v.y)
		ymax = max(ymax, v.y)
	}
	if smile {
		xmin = min(xmin, 0)
		xmax = max(xmax, 0)
	}
	xpad := max((xmax-xmin)*.05, 1e-6)
	if xmin == xmax {
		xpad = max(math.Abs(xmin)*.05, .01)
	}
	xmin -= xpad
	xmax += xpad
	if !smile {
		xmin = max(0, xmin) // days to expiry
	}
	ypad := max((ymax-ymin)*.12, .005)
	ymin = max(0, ymin-ypad)
	ymax += ypad
	x := func(v float64) float32 { return left + float32((v-xmin)/(xmax-xmin))*(right-left) }
	y := func(v float64) float32 { return bottom - float32((v-ymin)/(ymax-ymin))*(bottom-top) }
	for i := 0; i <= 3; i++ {
		v := ymin + (ymax-ymin)*float64(i)/3
		yy := y(v)
		p.Line(left, yy, right, yy, 1, k.grid)
		label(p, left-4, yy, span(fmt.Sprintf("%.1f%%", v*100), 10, k.muted, 400), alignEnd)
	}
	for i := 0; i <= 2; i++ {
		v := xmin + (xmax-xmin)*float64(i)/2
		f := fmt.Sprintf("%.1f", v)
		if smile {
			f = fmt.Sprintf("%+.2f", v)
		}
		label(p, x(v), bottom+10, span(f, 10, k.muted, 400), alignCenter)
	}
	if smile {
		p.Line(x(0), top, x(0), bottom, 1, k.muted.Alpha(.6))
	}
	for i, v := range points {
		xx, yy := x(v.x), y(v.y)
		if i > 0 {
			q := points[i-1]
			strokeLine(p, x(q.x), y(q.y), xx, yy, 1.3, k.accent.Alpha(.8), lineSolid)
		}
		p.Fill(ui.Rect{X: xx - 2, Y: yy - 2, W: 4, H: 4}, k.accent, 2)
	}
}
