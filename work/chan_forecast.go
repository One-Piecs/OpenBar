package main

import (
	"math"

	"candle/chanlun"
	"candle/lang"
	"candle/market"
)

const (
	chanForecastModelVersion = chanlun.ForecastModelVersion
	chanForecastParamVersion = chanlun.ForecastParamVersion
	chanAnalysisRuleVersion = chanlun.AnalysisRuleVersion
)

type chanForecastContext = chanlun.ForecastContext
type chanForecastLevel = chanlun.ForecastLevel
type chanForecastSide = chanlun.ForecastSide
type chanTimeframeAssessment = chanlun.TimeframeAssessment
type chanForecast = chanlun.Forecast

type chanForecastAnalysis struct {
	Chart          chanChart
	Bias           chanBias
	LastClosedTime int64
	RuleVersion    string
	Input          *chanSnapshotInput
	Confluence     *chanConfluenceSnapshot
}

func chanPositive(v float64) bool {
	return chanlun.Positive(v)
}

func chanUniqueStrings(values []string) []string {
	return chanlun.UniqueStrings(values)
}

func blankChanForecastSide(side string) chanForecastSide {
	return chanlun.BlankForecastSide(side)
}

func splitChanBars(bars []market.Bar, interval string, nowMs int64, replay bool) (closed []market.Bar, forming *market.Bar) {
	return splitAnalysisBars(bars, interval, nowMs, replay)
}

func chanBarAvailableAt(b chanForecastBar, interval string) int64 {
	if b.T <= 0 {
		return math.MaxInt64
	}
	if b.Open {
		return b.T
	}
	if iv, ok := intervalOf(interval); ok {
		return barClose(b.T, iv)
	}
	return b.T
}

func estimatedChanLevel(price float64) chanForecastLevel {
	return chanlun.EstimatedLevel(price)
}

func chanForecastReadySide(side string, price, vol float64, direction string, support, resistance chanForecastLevel, levels []chanForecastLevel, ctx chanForecastContext) chanForecastSide {
	return chanlun.ForecastReadySide(side, price, vol, direction, support, resistance, levels, ctx)
}

func validChanForecastGeometry(s chanForecastSide) bool {
	return chanlun.ValidForecastGeometry(s)
}

func chanMarketOf(symbol string) string { return analysisMarketOf(symbol) }

func buildChanForecast(candles []chanForecastBar, analysis chanForecastAnalysis, ctx chanForecastContext) chanForecast {
	return buildChanForecastWithClock(candles, analysis, ctx, chanBarAvailableAt)
}

func buildChanForecastWithClock(candles []chanForecastBar, analysis chanForecastAnalysis, ctx chanForecastContext, clock func(chanForecastBar,string)int64) chanForecast {
	return chanlun.BuildForecast(candles, chanlun.ForecastAnalysis{
		Chart: analysis.Chart,
		Bias: analysis.Bias,
		LastClosedTime: analysis.LastClosedTime,
		RuleVersion: analysis.RuleVersion,
		Input: analysis.Input,
		Confluence: analysis.Confluence,
	}, ctx, clock)
}

// Bilingual display helpers for the forecast panel and chart.

func chanForecastPeriodLabel(interval string) string {
	switch interval {
	case "1m":
		return lang.T("1分钟")
	case "5m":
		return lang.T("5分钟")
	case "15m":
		return lang.T("15分钟")
	case "30m":
		return lang.T("30分钟")
	case "1h":
		return lang.T("1小时|预判")
	case "4h":
		return lang.T("4小时|预判")
	case "1d":
		return lang.T("日线|预判")
	case "1w":
		return lang.T("周线|预判")
	case "1M":
		return lang.T("月线|预判")
	default:
		if iv, ok := intervalOf(interval); ok {
			return iv.name()
		}
		return interval
	}
}

func chanForecastTimeframeLabel(interval, direction string) string {
	period := chanForecastPeriodLabel(interval)
	switch direction {
	case "long":
		return lang.F("%s偏多", period)
	case "short":
		return lang.F("%s偏空", period)
	default:
		return lang.F("%s方向待明", period)
	}
}

func chanForecastTitleParts(f chanForecast, dataFresh bool) (selected, higher string) {
	if !dataFresh {
		return lang.T("数据待更新 · 暂不提供新预判"), ""
	}
	if f.Status != "ready" {
		return lang.F("%s数据不足", chanForecastPeriodLabel(f.Context.Interval)), ""
	}
	current := chanForecastTimeframeLabel(f.Context.Interval, f.Direction)
	tf := f.Timeframe
	if f.Direction == "neutral" || tf.Status == "unavailable" || tf.CurrentDirection != f.Direction || tf.HigherInterval == "" || tf.HigherDirection == "" {
		return current, ""
	}
	return current, chanForecastTimeframeLabel(tf.HigherInterval, tf.HigherDirection)
}

func chanForecastTitle(f chanForecast, dataFresh bool) string {
	selected, higher := chanForecastTitleParts(f, dataFresh)
	if higher == "" {
		return selected
	}
	return selected + " · " + higher
}

func chanForecastSummary(f chanForecast, dataFresh bool) string {
	if !dataFresh {
		return lang.T("行情恢复后继续跟踪冻结方案。")
	}
	if f.Status != "ready" {
		return lang.T("已完成K线不足，暂不生成操作价位。")
	}
	if f.Mode == "volatility" {
		return lang.T("已确认结构不足，先观察波动参考支撑与阻力。")
	}
	if f.Direction == "neutral" {
		return lang.T("当前方向不明确，先观察支撑与阻力。")
	}
	explanation := lang.F("入场区间、止损和止盈按%s计算。", chanForecastPeriodLabel(f.Context.Interval))
	if f.Timeframe.Status != "unavailable" {
		return explanation
	}
	if f.Timeframe.Reason == "no-higher-timeframe" {
		return explanation + " " + lang.T("未提供更大周期。")
	}
	return explanation + " " + lang.T("更大周期暂不可用。")
}

func chanForecastKindText(side chanForecastSide) string {
	switch side.Kind {
	case "breakout":
		return lang.T("突破后做多")
	case "pullback":
		return lang.T("回踩后做多")
	case "rebound":
		return lang.T("反弹后做空")
	default:
		return lang.T("跌破后做空")
	}
}

func chanForecastConditionText(side chanForecastSide, format func(float64) string) string {
	trigger := format(side.TriggerPrice)
	switch side.TriggerRule {
	case "touch-then-close-above":
		return lang.F("入场条件：先回踩入场区间，随后本周期K线结束价在区间内站上 %s。", trigger)
	case "touch-then-close-below":
		return lang.F("入场条件：先反弹至入场区间，随后本周期K线结束价在区间内跌回 %s 或以下。", trigger)
	case "close-above":
		return lang.F("入场条件：本周期K线结束价突破 %s，且仍在入场区间内；区间外不追价。", trigger)
	default:
		return lang.F("入场条件：本周期K线结束价跌破 %s，且仍在入场区间内；区间外不追价。", trigger)
	}
}

func chanForecastTargetLabel(index int, estimated bool) string {
	if index == 0 {
		if estimated {
			return lang.T("第一止盈（估算）")
		}
		return lang.T("第一止盈")
	}
	if estimated {
		return lang.T("第二止盈（估算）")
	}
	return lang.T("第二止盈")
}

func chanForecastRegimeText(r chanRegime) string {
	if r.Status != "ready" {
		return lang.T("历史不足，暂未分类")
	}
	switch r.State {
	case "trend":
		switch r.Direction {
		case "long":
			return lang.T("上行趋势")
		case "short":
			return lang.T("下行趋势")
		default:
			return lang.T("趋势行情")
		}
	case "range":
		return lang.T("区间震荡")
	case "volatile":
		return lang.T("高波动")
	default:
		return lang.T("趋势过渡")
	}
}

func chanForecastHigherText(f chanForecast) string {
	tf := f.Timeframe
	if tf.Status == "unavailable" {
		if tf.Reason == "no-higher-timeframe" {
			return lang.T("未提供更大周期")
		}
		return lang.T("暂无可用的同一时点数据")
	}
	switch tf.HigherDirection {
	case "long":
		return lang.T("偏多")
	case "short":
		return lang.T("偏空")
	default:
		return lang.T("方向尚不明确")
	}
}


// The current judgment and the frozen price plan are distinct views.
// Never show the old frozen judgment as a current higher-period result.
func chanDisplayedJudgment(expected chanForecastContext, draft chanForecast) chanForecast {
	if draft.ModelVersion == "" || draft.Context.Market != expected.Market ||
		draft.Context.Symbol != expected.Symbol || draft.Context.Interval != expected.Interval ||
		draft.Context.Source != expected.Source || draft.Context.Adjustment != expected.Adjustment {
		return chanForecast{Context: expected, Status: "insufficient", Timeframe: chanTimeframeAssessment{Status: "unavailable", Reason: "current-unavailable"}}
	}
	return draft
}

func (a *application) chanCurrentJudgment(s *series) chanForecast {
	scope, source, basis := a.chanMarketIdentity()
	ctx := chanForecastContext{Market: analysisMarketOf(a.symbol), Symbol: a.symbol, Interval: a.interval, Source: source, Adjustment: basis}
	if s.forecastKey.gen != a.gen || s.forecastKey.marketScope != scope || s.forecastKey.replay != a.replay.active {
		return chanDisplayedJudgment(ctx, chanForecast{})
	}
	return chanDisplayedJudgment(ctx, s.forecastDraft)
}

func chanHigherUnavailableLabel(h chanHigher,tf chanTimeframeAssessment,busy,fresh bool)string{
	switch{
	case !fresh:return lang.T("行情待核对 · 跟踪暂停")
	case tf.Reason=="no-higher-timeframe":return lang.T("未提供更大周期")
	case busy:return lang.T("正在核对高周期")
	case h.Status=="error":return lang.T("高周期请求失败")
	case h.Status=="stale":return lang.T("高周期数据过期")
	case h.Status=="insufficient":return lang.F("收盘样本 %d/35 · 不足",h.Bars)
	case h.Status=="ready":return lang.T("等待同一时点高周期数据")
	default:return lang.T("暂无可用的同源高周期")
	}
}
