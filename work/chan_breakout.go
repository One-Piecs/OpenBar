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
		for layer, zones := range [][]chanZone{chart.SegmentZones, chart.PenZones} {
			if len(zones) == 0 {
				continue
			}
			zone := zones[len(zones)-1]
			if zone.Broken || previous.C < zone.Low || previous.C > zone.High {
				continue
			}
			if current.C > zone.High {
				return chanBreakout{true, true, layer == 0, zone.High, current.T, barClose(current.T, iv), current.C}
			}
			if current.C < zone.Low {
				return chanBreakout{true, false, layer == 0, zone.Low, current.T, barClose(current.T, iv), current.C}
			}
		}
	}
	return chanBreakout{}
}
