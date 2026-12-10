package main

import (
	"fmt"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

func(a *application)watchChanLinkedPeriods(c *ui.Context,t *ui.Theme,k palette,s *series,ind *indicator){
	chanCard(c,k,func(){
		ctx,session,key,trusted:=a.chanLinkedContext()
		if s.linked.Key!=key||s.linked.Epoch!=a.cell.marketSource{
			open:=s.linked.Open
			s.linked=chanLinkedState{Open:open,Key:key,Epoch:a.cell.marketSource}
		}
		if ui.Button(c.Key("chan-linked-open"),lang.T("多周期联动 · 1H / 4H / 1D")).Clicked(){s.linked.Open=!s.linked.Open}
		if !s.linked.Open{return}
		if !trusted||!a.chanDataFresh(){ui.Text(c,lang.T("等待可核实的同源行情")).FontSize(10.5).TextColor(t.TextMuted);return}
		if s.linked.Busy{ui.Text(c,lang.T("正在读取联动周期")).FontSize(10.5).TextColor(t.TextMuted)}else if ui.Button(c.Key("chan-linked-load"),lang.T("刷新联动周期")).Clicked(){a.loadChanLinked(s,ctx,session,key)}
		cut:=a.chanLinkedCutoff(ctx,session)
		if cut<=0{return}
		ui.Text(c,lang.T("联动时刻")+" · "+chanValidationTimestamp(cut)).FontSize(10.5).TextColor(t.TextMuted)
		if s.linked.LoadedAt>0{ui.Text(c,lang.T("数据读取截至")+" · "+chanValidationTimestamp(s.linked.LoadedAt)).FontSize(10).TextColor(t.TextMuted)}
		for i,period:=range chanLinkedPeriods{
			r:=s.linked.Rows[i]
			if period==ctx.Interval{r.Bars=a.chanClosedInput()}
			if len(r.Bars)==0{ui.Text(c,period+" · "+lang.T("暂无已加载数据")).FontSize(11).TextColor(t.TextMuted);continue}
			o,ok:=s.linked.observation(i,r.Bars,ctx,session,period,cut,ind.Params[0]!=0,period==ctx.Interval)
			if !ok{ui.Text(c,period+" · "+lang.T("该时点暂无完整K线")).FontSize(11).TextColor(t.TextMuted);continue}
			label:=lang.T("暂无确认笔")
			if o.HasPen{label=lang.T("最近确认笔 ↓");if o.Direction>0{label=lang.T("最近确认笔 ↑")}}
			chanDivider(c,k)
			ui.Text(c,period+" · "+a.priceText(a.symbol,o.Bar.C)+" · "+label).FontSize(11.5).FontWeight(600).TextColor(k.text)
			ui.Text(c,chanValidationTimestamp(o.AsOf)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,fmt.Sprintf("O %s · H %s · L %s · C %s",a.priceText(a.symbol,o.Bar.O),a.priceText(a.symbol,o.Bar.H),a.priceText(a.symbol,o.Bar.L),a.priceText(a.symbol,o.Bar.C))).FontSize(10.5).TextColor(t.TextMuted)
		}
		ui.Text(c,lang.T("复用原生十字线时间；仅对照已收盘K线。历史快照需手动刷新。")).FontSize(10.5).TextColor(t.TextMuted)
	})
}
