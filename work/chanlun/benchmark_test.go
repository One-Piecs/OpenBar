package chanlun

import (
	"testing"

	"candle/market"
)

func benchmarkHistory(n int) []market.Bar {
	seed := uint32(42)
	next := func() int { seed = seed*1664525 + 1013904223; return int(seed >> 8) }
	bars := make([]market.Bar, n)
	price := 3000.
	for i := range bars {
		open := price
		price += float64(next()%31 - 15)
		bars[i] = market.Bar{T: int64(i+1)*60_000, O: open, C: price, H: max(open,price)+float64(next()%7), L: min(open,price)-float64(next()%7), V: 100}
	}
	return bars
}

func BenchmarkChanEngine(b *testing.B) {
	bars := benchmarkHistory(2400)
	b.Run("Structure", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ { _ = Analyze(bars, false) }
	})
	b.Run("StructureAndAssessment", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ { _ = Assess(bars, Analyze(bars, false)) }
	})
	b.Run("RebuildPlans", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ { _ = RebuildPlans(bars, false) }
	})
	b.Run("Calibration", func(b *testing.B) {
		current := Assess(bars, Analyze(bars, false))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ { _ = Calibrate(bars, false, current) }
	})
}
