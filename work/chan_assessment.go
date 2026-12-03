package main

import (
	"candle/market"
	"math"
)

// chanBias follows trend-workbench's structural factors on completed bars.
type chanBias struct {
	Long    int
	Factors [4]int
	State   [3]int
	Samples int
}

func assessChan(bars []market.Bar, chart chanChart) chanBias {
	result := chanBias{Long: 50, Samples: len(bars)}
	if len(bars) == 0 {
		return result
	}
	price := bars[len(bars)-1].C
	if n := len(chart.segmentZones); n > 0 {
		zone := chart.segmentZones[n-1]
		if price > zone.high {
			result.State[0] = 1
		} else if price < zone.low {
			result.State[0] = -1
		}
	}
	result.Factors[0] = result.State[0] * 18
	for i := len(chart.segments) - 1; i >= 0; i-- {
		if chart.segments[i].confirmed {
			if chart.segments[i].to.price > chart.segments[i].from.price {
				result.Factors[1] = 12
			} else {
				result.Factors[1] = -12
			}
			break
		}
	}
	for i := len(chart.pens) - 1; i >= 0; i-- {
		if chart.pens[i].confirmed {
			if chart.pens[i].to.price > chart.pens[i].from.price {
				result.State[1] = 1
			} else {
				result.State[1] = -1
			}
			break
		}
	}
	result.Factors[2] = result.State[1] * 7
	fast, slow, dea := bars[0].C, bars[0].C, 0.0
	for _, bar := range bars {
		fast += 2.0 / 13 * (bar.C - fast)
		slow += 2.0 / 27 * (bar.C - slow)
		dif := fast - slow
		dea += 2.0 / 10 * (dif - dea)
	}
	if price > 0 {
		momentum := 2 * (fast - slow - dea) / price
		if math.Abs(momentum) >= 0.0002 {
			if momentum > 0 {
				result.State[2] = 1
			} else {
				result.State[2] = -1
			}
		}
		result.Factors[3] = int(math.Floor(max(-10, min(10, momentum*15000)) + 0.5))
	}
	if len(bars) >= 35 {
		total := 50
		for _, f := range result.Factors {
			total += f
		}
		result.Long = max(10, min(90, total))
	}
	return result
}
