package main

import (
	"candle/chanlun"
	"candle/market"
)

const (
	chanRegimeVersion = chanlun.RegimeVersion
	chanRegimePeriod = chanlun.RegimePeriod
	chanRegimeRangeADXBelow = chanlun.RegimeRangeADXBelow
	chanRegimeTrendADXAtLeast = chanlun.RegimeTrendADXAtLeast
	chanRegimeAbsVolatilePct = chanlun.RegimeAbsVolatilePct
	chanRegimeRelVolatilePct = chanlun.RegimeRelVolatilePct
	chanRegimeVolatilePctRank = chanlun.RegimeVolatilePctRank
	chanRegimeVolLookback = chanlun.RegimeVolLookback
	chanRegimeMinVolSamples = chanlun.RegimeMinVolSamples
	chanFloatEps = chanlun.FloatEps
)

type chanForecastBar = chanlun.ForecastBar
type chanRegime = chanlun.Regime

func chanBarValidOHLCV(b market.Bar) bool { return chanlun.BarValidOHLCV(b) }
func evaluateChanRegime(bars []chanForecastBar, cutoffMs int64) chanRegime {
	return chanlun.EvaluateRegime(bars, cutoffMs)
}
func regimeAtLeast(value, threshold float64) bool { return chanlun.RegimeAtLeast(value, threshold) }
func priorPercentile(value float64, history []float64) (float64, bool) {
	return chanlun.PriorPercentile(value, history)
}
