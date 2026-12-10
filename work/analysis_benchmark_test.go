package main

import (
	"testing"
	"unsafe"

	"candle/market"
	"candle/pine"
)

// This fixture is deliberately compatible with the frozen pre-refactor
// revision, so baseline and candidate run identical workloads on one runner.
func analysisBenchmarkBars(n int) []market.Bar {
	seed := uint32(42)
	next := func() int { seed = seed*1664525 + 1013904223; return int(seed >> 8) }
	bars := make([]market.Bar, n)
	price := 3000.
	for i := range bars {
		open := price
		price += float64(next()%31 - 15)
		bars[i] = market.Bar{T: int64(i+1)*60_000, O: open, C: price, H: max(open, price)+float64(next()%7), L: min(open, price)-float64(next()%7), V: 100}
	}
	return bars
}

var analysisBenchmarkSeries *series
var analysisBenchmarkChart chanChart
var analysisBenchmarkBias chanBias
var analysisBenchmarkPlans [2]chanPlan
var analysisBenchmarkCalibration chanCalibration

func BenchmarkAnalysisRefactor(b *testing.B) {
	bars := analysisBenchmarkBars(2400)
	b.Run("SeriesAllocation", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			analysisBenchmarkSeries = &series{}
		}
		b.ReportMetric(float64(unsafe.Sizeof(series{})), "series-bytes")
	})
	b.Run("OrdinaryMA", func(b *testing.B) {
		k, _ := kindOf("ma")
		params := []float64{20}
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			s := &series{}
			s.update(k, params, "close", bars, 1, pine.Env{}, "", nil)
			analysisBenchmarkSeries = s
		}
	})
	b.Run("ChanStructure", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			analysisBenchmarkChart = analyzeChan(bars, false)
		}
	})
	b.Run("ChanStructureAndAssessment", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			analysisBenchmarkBias = assessChan(bars, analyzeChan(bars, false))
		}
	})
	b.Run("ChanPlanRebuild", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			analysisBenchmarkPlans = rebuildChanPlans(bars, false)
		}
	})
	b.Run("ChanCalibration", func(b *testing.B) {
		bias := assessChan(bars, analyzeChan(bars, false))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			analysisBenchmarkCalibration = calibrateChan(bars, false, bias)
		}
	})
}
