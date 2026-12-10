package main

import (
	"candle/chanlun"
	"candle/market"
)

// The runtime shares engine plan values; the persisted DTO remains unchanged.
type chanPlan = chanlun.Plan

func newChanPlan(bars []market.Bar, chart chanChart, long bool) chanPlan {
	return chanlun.NewPlan(bars, chart, long)
}
func rebuildChanPlans(bars []market.Bar, old bool) [2]chanPlan {
	return chanlun.RebuildPlans(bars, old)
}
func resumeChanPlans(bars []market.Bar, old bool, previous [2]chanPlan, last market.Bar, previousBars []market.Bar) ([2]chanPlan, bool) {
	return chanlun.ResumePlans(bars, old, previous, last, previousBars)
}
func chanBarsHash(bars []market.Bar) uint64 { return analysisBarsHash(bars) }
