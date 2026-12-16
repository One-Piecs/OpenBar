package main

import (
	"candle/chanlun"
	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) watchChanScenarios(t *ui.Theme, k palette, s *series, onPress func(bool)) {
	chanCard(k, func() {
		ui.Button(lang.T("条件走势推演")).Key("chan-scenarios").OnPress(onPress).OnClick(func() {
			s.scenariosOpen = !s.scenariosOpen
			a.refreshAnalysisUI()
		})
		if !s.scenariosOpen {
			return
		}
		if !a.chanDataFresh() {
			ui.Text(lang.T("等待可核实的同源行情")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			return
		}
		bars := a.chanClosedInput()
		if len(bars) == 0 || analysisBarsHash(bars) != s.chanInputHash {
			return
		}
		result, ok := chanlun.ConditionalScenarios(bars, s.structure)
		if !ok {
			return
		}
		format := func(v float64) string { return a.priceText(a.symbol, v) }
		basis := map[string]string{"segment-center": "线段中枢", "confirmed-pen": "最近确认笔区间", "recent-range": "近期参考区间"}[result.Basis]
		ui.Text(lang.T(basis)+" · "+format(result.Low)+" – "+format(result.High)).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.text))
		for _, v := range result.Cases {
			title, condition := "区间震荡", "重返或保持区间，尚未完成有效离开与回试"
			col := t.TextMuted
			switch v.Side {
			case "long":
				title, condition, col = "上破分支", "收盘向上离开，回试上沿不重返区间", k.upInk
				if v.Outside {
					condition = "已在区间上方；等待回试上沿守住"
				}
			case "short":
				title, condition, col = "下破分支", "收盘向下离开，反抽下沿不重返区间", k.downInk
				if v.Outside {
					condition = "已在区间下方；等待反抽下沿受阻"
				}
			}
			chanDivider(k)
			ui.Text(lang.T(title)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(col))
			if v.ReturnFirst {
				ui.Text(lang.T("需先重返区间")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
			ui.Text(lang.T(condition)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			if v.Side != "range" {
				ui.Text(lang.F("回试边界 %s · 进一步失效边界 %s", format(v.Boundary), format(v.Invalidation))).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
			ui.Textf("%s → %s → %s → %s", format(v.Points[0]), format(v.Points[1]), format(v.Points[2]), format(v.Points[3])).Style(mygostyle.FontSize(11), mygostyle.TextColor(col))
		}
		ui.Text(lang.T("条件路径仅为几何示意，无固定时间、无到达保证；不改变冻结方案。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	})
}
