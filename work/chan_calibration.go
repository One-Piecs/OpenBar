package main

import "candle/market"

type chanCalibration struct{ Up, Flat, Down, Samples int }

// Samples are disjoint historical prefixes, matched using the same three
// structural factors as trend-workbench.
func calibrateChan(bars []market.Bar, old bool, current chanBias) chanCalibration {
	var result chanCalibration
	const horizon = 12
	for i := 59; i+horizon < len(bars); i += horizon {
		prefix := bars[:i+1]
		state := assessChan(prefix, analyzeChan(prefix, old)).State
		distance := 0
		for j, v := range state {
			d := v - current.State[j]
			if d < 0 {
				d = -d
			}
			distance += d
		}
		if distance > 1 || bars[i].C <= 0 {
			continue
		}
		change := bars[i+horizon].C/bars[i].C - 1
		if change > .002 {
			result.Up++
		} else if change < -.002 {
			result.Down++
		} else {
			result.Flat++
		}
		result.Samples++
	}
	return result
}
