package chanlun

import (
	"candle/market"
	"math"
)

// Bias follows trend-workbench's structural factors on completed bars.
type Bias struct {
	Long    int
	Factors [4]int
	State   [3]int
	Samples int
}

func Assess(bars []market.Bar, chart Chart) Bias {
	result := Bias{Long: 50, Samples: len(bars)}
	if len(bars) == 0 {
		return result
	}
	price := bars[len(bars)-1].C
	if n := len(chart.SegmentZones); n > 0 {
		zone := chart.SegmentZones[n-1]
		if price > zone.High {
			result.State[0] = 1
		} else if price < zone.Low {
			result.State[0] = -1
		}
	}
	result.Factors[0] = result.State[0] * 18
	for i := len(chart.Segments) - 1; i >= 0; i-- {
		if chart.Segments[i].Confirmed {
			if chart.Segments[i].To.Price > chart.Segments[i].From.Price {
				result.Factors[1] = 12
			} else {
				result.Factors[1] = -12
			}
			break
		}
	}
	for i := len(chart.Pens) - 1; i >= 0; i-- {
		if chart.Pens[i].Confirmed {
			if chart.Pens[i].To.Price > chart.Pens[i].From.Price {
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

// HigherDirection uses only confirmed structural factors, excluding MACD.
// The pinned reference treats weak net scores (-6..6) as neutral.
func HigherDirection(b Bias) int {
	score := b.Factors[0] + b.Factors[1] + b.Factors[2]
	if score >= 7 {
		return 1
	}
	if score <= -7 {
		return -1
	}
	return 0
}
