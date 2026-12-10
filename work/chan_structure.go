package main

import (
	"candle/chanlun"
	"candle/market"
)

// The chart and engine share one structure representation. Aliases preserve
// local naming without converting slices or copying candidate points.
type chanPoint = chanlun.Point
type chanRange = chanlun.Range
type chanPivot = chanlun.Pivot
type chanLeg = chanlun.Leg
type chanZone = chanlun.Zone
type chanChart = chanlun.Chart

func chanFractals(bars []market.Bar) []chanPivot { return chanlun.Fractals(bars) }
func chanPens(fs []chanPivot, old bool) []chanLeg { return chanlun.Pens(fs, old) }
func chanSegments(lines []chanLeg) []chanLeg { return chanlun.Segments(lines) }
func chanZones(lines []chanLeg) []chanZone { return chanlun.Zones(lines) }
func analyzeChan(bars []market.Bar, old bool) chanChart { return chanlun.Analyze(bars, old) }
