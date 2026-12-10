package main

import (
	"math"

	"candle/market"
	"candle/pine"
)

// Historical native models belong to the strategy toolbox, not the ordinary
// indicator catalog. Their causal prefix scans run off the render thread.
var nativeBacktestKinds = []indKind{
	chanBacktestKind("strat_chan_forecast", "缠论预判策略", false),
	chanBacktestKind("strat_chan_plan", "缠论计划策略", true),
}

func chanBacktestKind(key, title string, historicalPlan bool) indKind {
	cfg := pine.StrategyConfig{InitialCapital: 10000, DefaultQtyType: "percent_of_equity", DefaultQtyValue: 95,
		CommissionType: "percent", CommissionValue: 0.05}
	inputs := []pine.Input{
		{Kind: "bool", Title: "老笔", Def: 0, Min: math.NaN(), Max: math.NaN(), Step: math.NaN()},
		{Kind: "bool", Title: "允许做空", Def: 1, Min: math.NaN(), Max: math.NaN(), Step: math.NaN()},
	}
	shortTitle := "Chan Outlook"
	if historicalPlan {
		shortTitle = "Chan Plan"
	}
	s := pine.NewNativeBacktest(title, shortTitle, cfg, inputs, func(bars []market.Bar, params []float64, env pine.Env) []pine.NativeEntry {
		old, short := params[0] != 0, params[1] != 0 && chanMarketOf(env.Ticker) != "cn"
		if historicalPlan {
			return chanHistoricalPlanEntries(bars, old, short)
		}
		return chanOutlookEntries(bars, old, short, chanForecastContext{Market: chanMarketOf(env.Ticker), Symbol: env.Ticker, Interval: env.WaveInterval})
	})
	return scriptKind(key, s, "策略", "缠论 CHAN 预判 计划 Strategy Backtest")
}

// Rebuild the forecast using each available prefix, without live journal,
// current higher-timeframe snapshot, or chart selection. Only the primary
// side is issued automatically.
func chanOutlookEntries(bars []market.Bar, old, allowShort bool, ctx chanForecastContext) []pine.NativeEntry {
	var out []pine.NativeEntry
	var book [2]chanForecastSnapshot
	fbars := make([]chanForecastBar, 0, len(bars))
	for i, bar := range bars {
		fbars = append(fbars, chanForecastBar{Bar: bar})
		var triggered []pine.NativeEntry
		for j := range book {
			s := &book[j]
			if s.Status == "" || s.terminal() {
				continue
			}
			before := s.Status
			s.advance(bar)
			if before == "waiting" && s.Status == "triggered" {
				side := s.selectedSide()
				dir := 1
				if j == 1 {
					dir = -1
				}
				triggered = append(triggered, pine.NativeEntry{Bar: i, Side: dir, Stop: side.InvalidationPrice, Target: side.Targets[1].Price})
			}
		}
		if len(triggered) == 1 && (triggered[0].Side > 0 || allowShort) {
			out = append(out, triggered[0])
		}
		if i < 34 || book[0].Status != "" && !book[0].terminal() && book[1].Status != "" && !book[1].terminal() {
			continue
		}
		prefix := bars[:i+1]
		chart := analyzeChan(prefix, old)
		f := buildChanForecast(fbars, chanForecastAnalysis{Chart: chart, Bias: assessChan(prefix, chart), LastClosedTime: bar.T, RuleVersion: chanAnalysisRuleVersion}, ctx)
		j := 0
		switch f.Direction {
		case "long":
		case "short":
			j = 1
		default:
			continue
		}
		s := &book[j]
		if s.Status != "" && (!s.terminal() || s.Forecast.LastClosedTime >= bar.T) {
			continue
		}
		created := chanBarAvailableAt(fbars[i], ctx.Interval)
		if next, ok := newChanForecastSnapshot(f, f.Direction, prefix, old, false, created, *s); ok {
			*s = next
		}
	}
	return out
}

// Historical plans use the panel state machine and frozen geometry.
func chanHistoricalPlanEntries(bars []market.Bar, old, allowShort bool) []pine.NativeEntry {
	var out []pine.NativeEntry
	var plans [2]chanPlan
	for i := 2; i < len(bars); i++ {
		bar := bars[i]
		var triggered []pine.NativeEntry
		for j := range plans {
			p := &plans[j]
			before := p.Status
			if before == "" {
				continue
			}
			p.Advance(bar)
			if before == "waiting" && p.Status == "triggered" {
				dir := 1
				if j == 1 {
					dir = -1
				}
				triggered = append(triggered, pine.NativeEntry{Bar: i, Side: dir, Stop: p.Stop, Target: p.Target2})
			}
		}
		if len(triggered) == 1 && (triggered[0].Side > 0 || allowShort) {
			out = append(out, triggered[0])
		}
		var chart chanChart
		built := false
		for j := range plans {
			p := &plans[j]
			if p.Status != "" && p.Status != "invalidated" && p.Status != "target" {
				continue
			}
			if !built {
				chart = analyzeChan(bars[:i+1], old)
				built = true
			}
			*p = newChanPlan(bars[:i+1], chart, j == 0)
		}
	}
	return out
}
