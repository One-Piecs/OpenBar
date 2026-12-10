package main

import (
	"candle/chanlun"
	"candle/market"
)

type chanBias = chanlun.Bias

func assessChan(bars []market.Bar, chart chanChart) chanBias {
	// Only the fields read by the assessment are necessary; pivots and
	// pen zones do not participate in the trend factors.
	return chanlun.Assess(bars, chanlun.Chart{
		Pens: chanMapSlice(chart.pens, engineLeg),
		Segments: chanMapSlice(chart.segments, engineLeg),
		SegmentZones: chanMapSlice(chart.segmentZones, engineZone),
	})
}
