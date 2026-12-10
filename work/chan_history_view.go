package main

import (
	"fmt"
	"sort"
	"time"

	"candle/chanlun"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

type chanHistorySignal struct{
	Index, Known int
	Price float64
	Label string
	Top bool
}

// Current confirmed structure observations, not a persisted event journal.
// Third-buy/sell confirmation is obtained from the actual confirmed retest
// segment; never present the historical pivot time as its availability time.
func chanHistorySignals(chart chanChart, signals []chanlun.DivergenceSignal,n int)[]chanHistorySignal{
	var out []chanHistorySignal
	for _,s:=range signals{
		if s.Index>=0&&s.Index<=s.Known&&s.Known<n{
			out=append(out,chanHistorySignal{s.Index,s.Known,s.Price,chanDivergenceLabel(s),s.Top})
		}
	}
	for _,z:=range chart.SegmentZones{
		if z.Candidate==nil{continue}
		for _,l:=range chart.Segments{
			if l.Confirmed&&l.To==*z.Candidate&&l.To.Index>=0&&l.Known>=l.To.Index&&l.Known<n{
				top:=l.To.Price<z.Low
				label:="类三买候选"
				if top{label="类三卖候选"}
				out=append(out,chanHistorySignal{l.To.Index,l.Known,l.To.Price,label,top})
				break
			}
		}
	}
	sort.SliceStable(out,func(i,j int)bool{return out[i].Known>out[j].Known||out[i].Known==out[j].Known&&out[i].Index>out[j].Index})
	return out
}

func (a *application) watchChanStructureHistory(c *ui.Context,t *ui.Theme,k palette,s *series){
	chanCard(c,k,func(){
		title:="历史信号与中枢"
		btn:=ui.ButtonBase(c.Key("chan-structure-history")).FillWidth().Height(26).Radius(4).Cursor(ui.CursorPointer).Label(lang.T(title))
		if btn.Hovered(){btn.Background(k.hover)}
		btn.Children(func(){
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func(){
				ui.Text(c,lang.T(title)).FontSize(12).FontWeight(600).TextColor(k.text)
				ui.Box(c).Grow(1)
				sign:="+"
				if s.structureHistoryOpen{sign="−"}
				ui.Text(c,sign).FontSize(13).TextColor(t.TextMuted)
			})
		})
		if btn.Clicked(){s.structureHistoryOpen=!s.structureHistoryOpen;c.Invalidate()}
		if !s.structureHistoryOpen{return}
		bars:=a.chanClosedInput()
		if len(bars)==0{return}
		date:=func(i int)string{
			if i<0||i>=len(bars){return "—"}
			return time.UnixMilli(bars[i].T).In(a.set.Chart.loc()).Format("01-02 15:04")
		}
		// Bound initial rendering; users can expand without rebuilding the engine.
		limit:=chanHistoryVisibleLimit(s.structureHistoryLimit)
		signals:=chanHistorySignals(s.structure,s.divergenceSignals,len(bars))
		ui.Text(c,fmt.Sprintf("%s · %d",lang.T("历史信号"),len(signals))).FontSize(11.5).FontWeight(600).TextColor(k.text)
		for _,v:=range signals[:min(limit,len(signals))]{
			col:=k.upInk
			if v.Top{col=k.downInk}
			ui.Column(c).FillWidth().Gap(2).Children(func(){
				ui.Text(c,lang.T(v.Label)+" · "+a.priceText(a.symbol,v.Price)).FontSize(11.5).TextColor(col)
				ui.Text(c,lang.T("端点K线")+" "+date(v.Index)+" · "+lang.T("确认K线")+" "+date(v.Known)).FontSize(10.5).TextColor(t.TextMuted)
			})
		}
		for _,layer:=range []struct{label string;zones []chanZone}{{"线段中枢",s.structure.SegmentZones},{"笔中枢",s.structure.PenZones}}{
			chanDivider(c,k)
			ui.Text(c,fmt.Sprintf("%s · %d",lang.T(layer.label),len(layer.zones))).FontSize(11.5).FontWeight(600).TextColor(k.text)
			for i:=len(layer.zones)-1;i>=max(0,len(layer.zones)-limit);i--{
				z:=layer.zones[i]
				state:="未破坏"
				if z.Broken{state="已破坏"}
				ui.Text(c,fmt.Sprintf("#%d · ZD %s / ZG %s · %s",i+1,a.priceText(a.symbol,z.Low),a.priceText(a.symbol,z.High),lang.T(state))).FontSize(11).TextColor(k.text)
				ui.Text(c,date(z.First)+" – "+date(z.Last)).FontSize(10.5).TextColor(t.TextMuted)
			}
		}
		if len(signals)>limit||len(s.structure.PenZones)>limit||len(s.structure.SegmentZones)>limit{
			more:=ui.ButtonBase(c.Key("chan-structure-history-more")).FillWidth().Height(24).Center().Radius(4).Cursor(ui.CursorPointer).Label(lang.T("更多历史结构"))
			more.Children(func(){ui.Text(c,lang.T("更多历史结构")).FontSize(11).TextColor(k.accent)})
			if more.Clicked(){s.structureHistoryLimit=limit+10;c.Invalidate()}
		}
		if limit>3 {
			if ui.Button(c.Key("chan-structure-history-less"),lang.T("收起历史结构")).Clicked(){
				s.structureHistoryLimit=0;c.Invalidate()
			}
		}
		ui.Text(c,lang.T("当前历史窗口内已确认结构，不是独立信号日志。")).FontSize(10.5).TextColor(t.TextMuted)
	})
}

// Show coordination independently of the user's long/short inspection choice.
func watchChanPlanDecision(c *ui.Context,t *ui.Theme,k palette,s *series){
	d:=chanlun.CoordinatePlans(s.plans,s.bias)
	label:=map[string]string{"unavailable":"当前无有效计划","conflict":"多空冲突 · 暂不提示新方向","tracking":"已触发 · 跟踪原计划","waiting":"等待K线结束确认"}[d.State]
	dir:=map[string]string{"long":"多头","short":"空头","neutral":"方向待明"}[d.Direction]
	colour:=t.TextMuted
	if d.State=="conflict"{colour=k.amber}else if d.Direction=="long"{colour=k.upInk}else if d.Direction=="short"{colour=k.downInk}
	ui.Text(c,lang.T(label)+" · "+lang.T(dir)).FontSize(11.5).FontWeight(600).TextColor(colour)
	if d.State=="tracking"{ui.Text(c,lang.T("结构方向变化不取消已触发计划")).FontSize(10.5).TextColor(t.TextMuted)}
	status:=func(p chanPlan)string{
		label:=map[string]string{"waiting":"未触发","triggered":"已触发","invalidated":"已失效","target":"目标已到"}[p.Status]
		if label==""{return "—"};return lang.T(label)
	}
	ui.Text(c,lang.T("做多")+" "+status(s.plans[0])+" · "+lang.T("做空")+" "+status(s.plans[1])).FontSize(10.5).TextColor(t.TextMuted)
}

// View-only limit; the full confirmed structure remains available.
func chanHistoryVisibleLimit(requested int) int {return max(3,requested)}
