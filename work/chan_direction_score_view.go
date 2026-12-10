package main

import(
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

func(a *application)watchChanDirection(c *ui.Context,t *ui.Theme,k palette,s *series){
	if a.replay.active{return}
	if ui.Button(c.Key("chan-direction-score"),lang.T("方向计分板 · 未来12根收盘K线")).Clicked(){s.directionOpen=!s.directionOpen}
	if !s.directionOpen{return}
	if s.directionErr!=""{ui.Text(c,lang.T("方向统计保存失败")).FontSize(10.5).TextColor(k.downInk)}
	if len(s.directionBooks)==0{ui.Text(c,lang.T("尚无可核实的方向观察")).FontSize(10.5).TextColor(t.TextMuted)}
	for _,b:=range s.directionBooks{
		chanDivider(c,k)
		ui.Text(c,b.Version).FontSize(10.5).TextColor(k.text)
		ui.Text(c,lang.F("观察 %d · 待完成 %d · 数据断档 %d · 中性 %d",b.Seen,len(b.Pending),b.Gap,b.Abstained)).FontSize(10.5).TextColor(t.TextMuted)
		if b.Calls>0{ui.Text(c,lang.F("方向命中 %d/%d（%.1f%%）",b.Hits,b.Calls,100*float64(b.Hits)/float64(b.Calls))).FontSize(11.5).TextColor(k.text)}
		if b.Pairs>0{
			ui.Text(c,lang.F("同样本模型 %d/%d · 简单基线 %d/%d",b.PairedHits,b.Pairs,b.BaselineHits,b.Pairs)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,lang.F("非重叠配对 %d · 仅模型命中 %d · 仅基线命中 %d",b.SeparatePairs,b.WinsOnly,b.LossesOnly)).FontSize(10.5).TextColor(t.TextMuted)
		}
		if b.SeparatePairs<30{ui.Text(c,lang.T("独立配对样本不足30")).FontSize(10.5).TextColor(k.amber)}
	}
	ui.Text(c,lang.T("仅实时发布后的完整K线；中性不计方向命中率。不是成交或收益统计。")).FontSize(10.5).TextColor(t.TextMuted)
}
