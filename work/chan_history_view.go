package main

import (
	"sort"
	"time"

	"candle/chanlun"
	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type chanHistorySignal struct {
	Index, Known int
	Price        float64
	Label        string
	Top          bool
}

// Current confirmed structure observations, not a persisted event journal.
// Third-buy/sell confirmation is obtained from the actual confirmed retest
// segment; never present the historical pivot time as its availability time.
func chanHistorySignals(chart chanChart, signals []chanlun.DivergenceSignal, n int) []chanHistorySignal {
	var out []chanHistorySignal
	for _, s := range signals {
		if s.Index >= 0 && s.Index <= s.Known && s.Known < n {
			out = append(out, chanHistorySignal{s.Index, s.Known, s.Price, chanDivergenceLabel(s), s.Top})
		}
	}
	for _, z := range chart.SegmentZones {
		if z.Candidate == nil {
			continue
		}
		for _, l := range chart.Segments {
			if l.Confirmed && l.To == *z.Candidate && l.To.Index >= 0 && l.Known >= l.To.Index && l.Known < n {
				top := l.To.Price < z.Low
				label := "类三买候选"
				if top {
					label = "类三卖候选"
				}
				out = append(out, chanHistorySignal{l.To.Index, l.Known, l.To.Price, label, top})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Known > out[j].Known || out[i].Known == out[j].Known && out[i].Index > out[j].Index
	})
	return out
}

func (a *application) watchChanStructureHistory(t *ui.Theme, k palette, s *series, onPress func(bool)) {
	chanCard(k, func() {
		title := "历史信号与中枢"
		btn := ui.ButtonBase().Key("chan-structure-history").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(26), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T(title))
		btn.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		btn.Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Text(lang.T(title)).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
				ui.Box().Style(mygostyle.Grow(1))
				sign := "+"
				if s.structureHistoryOpen {
					sign = "−"
				}
				ui.Text(sign).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.TextMuted))
			})
		})
		btn.OnPress(onPress).OnClick(func() {
			s.structureHistoryOpen = !s.structureHistoryOpen
			a.refreshAnalysisUI()
		})
		if !s.structureHistoryOpen {
			return
		}
		bars := a.chanClosedInput()
		if len(bars) == 0 {
			return
		}
		date := func(i int) string {
			if i < 0 || i >= len(bars) {
				return "—"
			}
			return time.UnixMilli(bars[i].T).In(a.set.Chart.loc()).Format("01-02 15:04")
		}
		// Bound initial rendering; users can expand without rebuilding the engine.
		limit := chanHistoryVisibleLimit(s.structureHistoryLimit)
		signals := chanHistorySignals(s.structure, s.divergenceSignals, len(bars))
		ui.Textf("%s · %d", lang.T("历史信号"), len(signals)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
		for _, v := range signals[:min(limit, len(signals))] {
			col := k.upInk
			if v.Top {
				col = k.downInk
			}
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2)).Children(func() {
				ui.Text(lang.T(v.Label)+" · "+a.priceText(a.symbol, v.Price)).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(col))
				ui.Text(lang.T("端点K线")+" "+date(v.Index)+" · "+lang.T("确认K线")+" "+date(v.Known)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			})
		}
		for _, layer := range []struct {
			label string
			zones []chanZone
		}{{"线段中枢", s.structure.SegmentZones}, {"笔中枢", s.structure.PenZones}} {
			chanDivider(k)
			ui.Textf("%s · %d", lang.T(layer.label), len(layer.zones)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
			for i := len(layer.zones) - 1; i >= max(0, len(layer.zones)-limit); i-- {
				z := layer.zones[i]
				state := "未破坏"
				if z.Broken {
					state = "已破坏"
				}
				ui.Textf("#%d · ZD %s / ZG %s · %s", i+1, a.priceText(a.symbol, z.Low), a.priceText(a.symbol, z.High), lang.T(state)).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.text))
				ui.Text(date(z.First)+" – "+date(z.Last)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
		}
		if len(signals) > limit || len(s.structure.PenZones) > limit || len(s.structure.SegmentZones) > limit {
			more := ui.ButtonBase().Key("chan-structure-history-more").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(24), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("更多历史结构"))
			more.Children(func() {
				ui.Text(lang.T("更多历史结构")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.accent))
			})
			more.OnPress(onPress).OnClick(func() {
				s.structureHistoryLimit = limit + 10
				a.refreshAnalysisUI()
			})
		}
		if limit > 3 {
			ui.Button(lang.T("收起历史结构")).Key("chan-structure-history-less").OnPress(onPress).OnClick(func() {
				s.structureHistoryLimit = 0
				a.refreshAnalysisUI()
			})
		}
		ui.Text(lang.T("当前历史窗口内已确认结构，不是独立信号日志。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	})
}

// Show coordination independently of the user's long/short inspection choice.
func watchChanPlanDecision(t *ui.Theme, k palette, s *series) {
	d := chanlun.CoordinatePlans(s.plans, s.bias)
	label := map[string]string{"unavailable": "当前无有效计划", "conflict": "多空冲突 · 暂不提示新方向", "tracking": "已触发 · 跟踪原计划", "waiting": "等待K线结束确认"}[d.State]
	dir := map[string]string{"long": "多头", "short": "空头", "neutral": "方向待明"}[d.Direction]
	colour := t.TextMuted
	if d.State == "conflict" {
		colour = k.amber
	} else if d.Direction == "long" {
		colour = k.upInk
	} else if d.Direction == "short" {
		colour = k.downInk
	}
	ui.Text(lang.T(label)+" · "+lang.T(dir)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(colour))
	if d.State == "tracking" {
		ui.Text(lang.T("结构方向变化不取消已触发计划")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	}
	status := func(p chanPlan) string {
		label := map[string]string{"waiting": "未触发", "triggered": "已触发", "invalidated": "已失效", "target": "目标已到"}[p.Status]
		if label == "" {
			return "—"
		}
		return lang.T(label)
	}
	ui.Text(lang.T("做多")+" "+status(s.plans[0])+" · "+lang.T("做空")+" "+status(s.plans[1])).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
}

// View-only limit; the full confirmed structure remains available.
func chanHistoryVisibleLimit(requested int) int { return max(3, requested) }
