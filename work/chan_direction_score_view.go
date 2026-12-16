package main

import (
	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
)

func (a *application) watchChanDirection(t *ui.Theme, k palette, s *series, onPress func(bool)) {
	if a.replay.active {
		return
	}
	ui.Button(lang.T("方向计分板 · 未来12根收盘K线")).Key("chan-direction-score").OnPress(onPress).OnClick(func() {
		s.directionOpen = !s.directionOpen
		a.refreshAnalysisUI()
	})
	if !s.directionOpen {
		return
	}
	if s.directionErr != "" {
		ui.Text(lang.T("方向统计保存失败")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.downInk))
	}
	if len(s.directionBooks) == 0 {
		ui.Text(lang.T("尚无可核实的方向观察")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	}
	if len(s.directionBooks) > 0 {
		ui.Button(lang.T("方向详细统计")).Key("chan-direction-tech").OnPress(onPress).OnClick(func() {
			s.directionTechOpen = !s.directionTechOpen
			a.refreshAnalysisUI()
		})
	}
	for i, b := range s.directionBooks {
		chanDivider(k)
		ui.Text(chanStatsGroupLabel(b.Version, i+1, true)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
		ui.Text(lang.F("观察样本 %d · 待完成 %d", b.Seen, len(b.Pending))).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.text))
		if b.Calls > 0 {
			ui.Text(lang.F("方向命中 %d/%d（%.1f%%）", b.Hits, b.Calls, 100*float64(b.Hits)/float64(b.Calls))).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(k.text))
		} else {
			ui.Text(lang.T("尚无已完成的方向样本")).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
		}
		if b.Gap > 0 || b.Abstained > 0 || s.directionTechOpen {
			ui.Text(lang.F("数据断档 %d · 中性 %d", b.Gap, b.Abstained)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		if b.Pairs > 0 {
			ui.Text(lang.F("同样本模型 %d/%d · 简单基线 %d/%d", b.PairedHits, b.Pairs, b.BaselineHits, b.Pairs)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			if s.directionTechOpen {
				ui.Text(lang.F("非重叠配对 %d · 仅模型命中 %d · 仅基线命中 %d", b.SeparatePairs, b.WinsOnly, b.LossesOnly)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
		}
		if b.SeparatePairs >= 30 {
			n := float64(b.SeparatePairs)
			diff := float64(b.WinsOnly-b.LossesOnly) / n
			// Conservative simultaneous Wilson bounds on the two discordant
			// marginal proportions (Bonferroni, each 97.5%).
			lo, hi := chanPairedBounds(b.WinsOnly, b.LossesOnly, b.SeparatePairs)
			ui.Text(lang.F("非重叠配对优势 %.1fpp · 95%%区间 [%.1f, %.1f]", 100*diff, 100*lo, 100*hi)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		if b.SeparatePairs < 30 {
			ui.Text(lang.F("对照样本 %d/30 · 继续积累，暂不评价模型优势", b.SeparatePairs)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.amber))
		}
	}
	ui.Text(lang.T("仅实时发布后的完整K线；中性不计方向命中率。不是成交或收益统计。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
}

func chanPairedBounds(wins, losses, n int) (float64, float64) {
	if n <= 0 || wins < 0 || losses < 0 || wins+losses > n {
		return -1, 1
	}
	bound := func(k int) (float64, float64) {
		const z = 2.2414027276
		p := float64(k) / float64(n)
		nf := float64(n)
		d := 1 + z*z/nf
		m := (p + z*z/(2*nf)) / d
		h := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / d
		return max(0, m-h), min(1, m+h)
	}
	wl, wh := bound(wins)
	ll, lh := bound(losses)
	return max(-1, wl-lh), min(1, wh-ll)
}
