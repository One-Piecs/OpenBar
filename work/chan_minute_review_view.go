package main

import (
	"fmt"

	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type chanJournalMinuteResult struct {
	Key     string
	Targets [2]chanMinuteEvidence
}

func (a *application) watchChanJournalMinute(t *ui.Theme, k palette, s *series, r chanForecastSnapshot, onPress func(bool)) {
	parent, ok := chanJournalAmbiguous(r)
	if !ok || a.replay.active {
		return
	}
	scope, source, basis := a.chanMarketIdentity()
	ctx := r.Forecast.Context
	if r.Scope != scope || ctx.Source != source || ctx.Adjustment != basis || ctx.Symbol != a.symbol || ctx.Interval != a.interval {
		return
	}
	key := fmt.Sprintf("%s|%d|%d", r.Side, r.Created, r.Ended)
	if s.minuteReview.Key == key {
		for i, v := range s.minuteReview.Targets {
			ui.Textf("T%d · %s", i+1, chanMinuteReviewLabel(v)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			if v.Status == "minute" {
				ui.Text(chanValidationTimestamp(v.At)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
		}
	}
	if s.minuteReviewBusy {
		return
	}
	ui.Button(lang.T("核对同源1分钟K线")).Key("chan-minute-" + key).OnPress(onPress).OnClick(func() {
		defer a.refreshAnalysisUI()
		feed := a.chanMinuteFeed(ctx)
		session := analysisSessionTag(a, a.symbol)
		cell, gen := a.cell, a.gen
		epoch, replayGen := cell.marketSource, a.analysisReplayGen
		work := a.chanWorkContext()
		s.minuteReviewBusy = true
		a.spawn(func() {
			l := chanMinuteLoader{ctx: work, feed: feed, context: ctx, session: session, remaining: 1}
			p := r.selectedSide()
			result := chanJournalMinuteResult{Key: key}
			for i := range result.Targets {
				result.Targets[i] = l.review(parent, r.Side == "long", p.InvalidationPrice, p.Targets[i].Price)
			}
			a.post(func() {
				a.on(cell, func() {
					s.minuteReviewBusy = false
					current, _, _ := a.chanMarketIdentity()
					if work.Err() != nil || cell.gen != gen || cell.analysisReplayGen != replayGen || cell.marketSource != epoch || current != scope || a.replay.active || analysisSessionTag(a, a.symbol) != session {
						return
					}
					s.minuteReview = result
					a.refreshAnalysisUI()
				})
			})
		})
	})
}

func chanMinuteReviewLabel(v chanMinuteEvidence) string {
	if v.Status == "minute" {
		switch v.Reason {
		case "gap-stop":
			return lang.T("开盘跳空触及止损")
		case "stop":
			return lang.T("先触及止损")
		case "target":
			return lang.T("先触及目标")
		default:
			return lang.T("分钟核对完成")
		}
	}
	switch v.Status {
	case "same-minute":
		return lang.T("同一分钟触及两侧，顺序不明")
	case "inconsistent-ohlc":
		return lang.T("分钟与母K线价格不一致")
	case "unsupported-period":
		return lang.T("该周期不支持分钟核对")
	case "incomplete-minutes":
		return lang.T("分钟K线不完整")
	case "missing-minutes":
		return lang.T("分钟历史读取失败")
	case "untouched":
		return lang.T("未观察到目标或止损触及")
	case "incompatible-source":
		return lang.T("暂无可核实的同源分钟行情")
	case "request-limit":
		return lang.T("已达分钟核对次数上限")
	case "cancelled":
		return lang.T("分钟核对已取消")
	default:
		return lang.T("分钟核对结果不可用")
	}
}
