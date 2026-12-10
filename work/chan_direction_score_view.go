package main

import(
	"candle/lang"
	"math"
	"github.com/egoist/mygo/ui"
)

func(a *application)watchChanDirection(c *ui.Context,t *ui.Theme,k palette,s *series){
	if a.replay.active{return}
	if ui.Button(c.Key("chan-direction-score"),lang.T("方向计分板 · 未来12根收盘K线")).Clicked(){s.directionOpen=!s.directionOpen}
	if !s.directionOpen{return}
	if s.directionErr!=""{ui.Text(c,lang.T("方向统计保存失败")).FontSize(10.5).TextColor(k.downInk)}
	if len(s.directionBooks)==0{ui.Text(c,lang.T("尚无可核实的方向观察")).FontSize(10.5).TextColor(t.TextMuted)}
	if len(s.directionBooks)>0{
		if ui.Button(c.Key("chan-direction-tech"),lang.T("方向统计及技术详情")).Clicked(){s.directionTechOpen=!s.directionTechOpen}
	}
	for i,b:=range s.directionBooks{
		chanDivider(c,k)
		ui.Text(c,chanStatsGroupLabel(b.Version,i+1,true)).FontSize(11.5).FontWeight(600).TextColor(k.text)
		ui.Text(c,lang.F("观察样本 %d · 待完成 %d",b.Seen,len(b.Pending))).FontSize(11).TextColor(k.text)
		if b.Calls>0{ui.Text(c,lang.F("方向命中 %d/%d（%.1f%%）",b.Hits,b.Calls,100*float64(b.Hits)/float64(b.Calls))).FontSize(11.5).TextColor(k.text)}else{
			ui.Text(c,lang.T("尚无已完成的方向样本")).FontSize(11).TextColor(t.TextMuted)
		}
		if b.Gap>0||b.Abstained>0||s.directionTechOpen{
			ui.Text(c,lang.F("数据断档 %d · 中性 %d",b.Gap,b.Abstained)).FontSize(10.5).TextColor(t.TextMuted)
		}
		if s.directionTechOpen{ui.Text(c,b.Version).FontSize(10).TextColor(t.TextMuted)}
		if b.Pairs>0{
			ui.Text(c,lang.F("同样本模型 %d/%d · 简单基线 %d/%d",b.PairedHits,b.Pairs,b.BaselineHits,b.Pairs)).FontSize(10.5).TextColor(t.TextMuted)
			if s.directionTechOpen{ui.Text(c,lang.F("非重叠配对 %d · 仅模型命中 %d · 仅基线命中 %d",b.SeparatePairs,b.WinsOnly,b.LossesOnly)).FontSize(10.5).TextColor(t.TextMuted)}
		}
		if b.SeparatePairs>=30{
			n:=float64(b.SeparatePairs)
			diff:=float64(b.WinsOnly-b.LossesOnly)/n
			// Conservative simultaneous Wilson bounds on the two discordant
			// marginal proportions (Bonferroni, each 97.5%).
			lo,hi:=chanPairedBounds(b.WinsOnly,b.LossesOnly,b.SeparatePairs)
			ui.Text(c,lang.F("非重叠配对优势 %.1fpp · 95%%区间 [%.1f, %.1f]",100*diff,100*lo,100*hi)).FontSize(10.5).TextColor(t.TextMuted)
		}
		if b.SeparatePairs<30{ui.Text(c,lang.F("对照样本 %d/30 · 继续积累，暂不评价模型优势",b.SeparatePairs)).FontSize(10.5).TextColor(k.amber)}
	}
	ui.Text(c,lang.T("仅实时发布后的完整K线；中性不计方向命中率。不是成交或收益统计。")).FontSize(10.5).TextColor(t.TextMuted)
}

func chanPairedBounds(wins,losses,n int)(float64,float64){
	if n<=0||wins<0||losses<0||wins+losses>n{return -1,1}
	bound:=func(k int)(float64,float64){
		const z=2.2414027276
		p:=float64(k)/float64(n)
		nf:=float64(n)
		d:=1+z*z/nf
		m:=(p+z*z/(2*nf))/d
		h:=z*math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf))/d
		return max(0,m-h),min(1,m+h)
	}
	wl,wh:=bound(wins);ll,lh:=bound(losses)
	return max(-1,wl-lh),min(1,wh-ll)
}
