package main

import (
	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) watchChanLinkedPeriods(t *ui.Theme, k palette, s *series, ind *indicator, onPress func(bool)) {
	chanCard(k, func() {
		ctx, session, key, trusted := a.chanLinkedContext()
		if s.linked.Key != key || s.linked.Epoch != a.cell.marketSource {
			open := s.linked.Open
			s.linked = chanLinkedState{Open: open, Key: key, Epoch: a.cell.marketSource}
		}
		ui.Button(lang.T("多周期联动 · 1H / 4H / 1D")).Key("chan-linked-open").OnPress(onPress).OnClick(func() {
			s.linked.Open = !s.linked.Open
			a.refreshAnalysisUI()
		})
		if !s.linked.Open {
			return
		}
		if !trusted || !a.chanDataFresh() {
			ui.Text(lang.T("等待可核实的同源行情")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			return
		}
		if s.linked.Busy {
			ui.Text(lang.T("正在读取联动周期")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		} else {
			ui.Button(lang.T("刷新联动周期")).Key("chan-linked-load").OnPress(onPress).OnClick(func() {
				a.loadChanLinked(s, ctx, session, key)
				a.refreshAnalysisUI()
			})
		}
		cut := a.chanLinkedCutoff(ctx, session)
		if cut <= 0 {
			return
		}
		ui.Text(lang.T("联动时刻")+" · "+chanValidationTimestamp(cut)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		if s.linked.LoadedAt > 0 {
			ui.Text(lang.T("数据读取截至")+" · "+chanValidationTimestamp(s.linked.LoadedAt)).Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted))
		}
		for i, period := range chanLinkedPeriods {
			r := s.linked.Rows[i]
			if period == ctx.Interval {
				r.Bars = a.chanClosedInput()
			}
			if len(r.Bars) == 0 {
				ui.Text(period+" · "+lang.T("暂无已加载数据")).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
				continue
			}
			o, ok := s.linked.observation(i, r.Bars, ctx, session, period, cut, ind.Params[0] != 0, period == ctx.Interval)
			if !ok {
				ui.Text(period+" · "+lang.T("该时点暂无完整K线")).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
				continue
			}
			label := lang.T("暂无确认笔")
			if o.HasPen {
				label = lang.T("最近确认笔 ↓")
				if o.Direction > 0 {
					label = lang.T("最近确认笔 ↑")
				}
			}
			chanDivider(k)
			ui.Text(period+" · "+a.priceText(a.symbol, o.Bar.C)+" · "+label).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
			ui.Text(chanValidationTimestamp(o.AsOf)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			ui.Textf("O %s · H %s · L %s · C %s", a.priceText(a.symbol, o.Bar.O), a.priceText(a.symbol, o.Bar.H), a.priceText(a.symbol, o.Bar.L), a.priceText(a.symbol, o.Bar.C)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		ui.Text(lang.T("复用原生十字线时间；仅对照已收盘K线。历史快照需手动刷新。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	})
}
