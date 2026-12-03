package main

import "candle/market"

type chanBreakout struct {
	Found      bool
	Up         bool
	Segment    bool
	Boundary   float64
	Start, End int64
	Close      float64
}

// chanRecentBreakout uses the center available before the crossing candle.
func chanRecentBreakout(bars []market.Bar, interval string, old bool) chanBreakout {
	iv, ok := intervalOf(interval)
	if !ok {
		return chanBreakout{}
	}
	for i := len(bars) - 1; i >= max(2, len(bars)-12); i-- {
		previous, current := bars[i-1], bars[i]
		if barClose(previous.T, iv) != current.T || previous.C == current.C {
			continue
		}
		chart := analyzeChan(bars[:i], old)
		for layer, zones := range [][]chanZone{chart.segmentZones, chart.penZones} {
			if len(zones) == 0 {
				continue
			}
			zone := zones[len(zones)-1]
			if zone.broken || previous.C < zone.low || previous.C > zone.high {
				continue
			}
			if current.C > zone.high {
				return chanBreakout{true, true, layer == 0, zone.high, current.T, barClose(current.T, iv), current.C}
			}
			if current.C < zone.low {
				return chanBreakout{true, false, layer == 0, zone.low, current.T, barClose(current.T, iv), current.C}
			}
		}
	}
	return chanBreakout{}
}
