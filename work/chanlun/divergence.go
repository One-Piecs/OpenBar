package chanlun

import (
	"math"

	"candle/market"
)

// DivergenceSignal is a historical momentum observation, not a confirmed
// buy/sell point. Known is the raw bar index at which the segment was confirmed.
type DivergenceSignal struct {
	Point
	Top, Trend bool
	Known int
	AreaRatio float64
}

// DivergenceSignals follows trend-workbench's confirmed same-direction
// segment comparison, MACD(12,26,9) absolute histogram area and 85% threshold.
// Only closed raw candles supplied by the caller participate. Invalid history
// is not bridged for this additional observation.
func DivergenceSignals(bars []market.Bar, chart Chart) []DivergenceSignal {
	if len(bars) == 0 || len(chart.Segments) < 3 {
		return nil
	}
	hist := make([]float64, len(bars))
	fast, slow, dea := bars[0].C, bars[0].C, 0.0
	for i, b := range bars {
		if !BarValidOHLCV(b) || i > 0 && b.T <= bars[i-1].T {
			return nil
		}
		fast += 2.0 / 13 * (b.C - fast)
		slow += 2.0 / 27 * (b.C - slow)
		dif := fast - slow
		dea += 2.0 / 10 * (dif - dea)
		hist[i] = math.Abs(2 * (dif - dea))
	}
	return divergenceCandidates(hist, chart.Segments)
}

func divergenceCandidates(hist []float64, segments []Leg) []DivergenceSignal {
	var lines []Leg
	var areas []float64
	for _, l := range segments {
		if !l.Confirmed {
			continue
		}
		if l.From.Index < 0 || l.To.Index <= l.From.Index || l.To.Index >= len(hist) ||
			l.Known < l.To.Index || l.Known >= len(hist) || l.From.Price <= 0 || l.To.Price <= 0 ||
			math.IsNaN(l.From.Price) || math.IsNaN(l.To.Price) || math.IsInf(l.From.Price, 0) || math.IsInf(l.To.Price, 0) ||
			l.From.Price == l.To.Price {
			// Do not bridge an invalid or not-yet-known confirmed segment.
			lines, areas = nil, nil
			continue
		}
		area := 0.0
		for _, v := range hist[l.From.Index:l.To.Index+1] {
			area += math.Abs(v)
		}
		lines = append(lines, l)
		areas = append(areas, area)
	}
	var out []DivergenceSignal
	for i := 2; i < len(lines); i++ {
		prev, now := lines[i-2], lines[i]
		top := now.To.Price > now.From.Price
		if (prev.To.Price > prev.From.Price) != top || prev.Known > now.Known ||
			lines[i-1].Known > now.Known || prev.To.Index >= now.From.Index {
			continue
		}
		if top && now.To.Price <= prev.To.Price || !top && now.To.Price >= prev.To.Price {
			continue
		}
		before, after := areas[i-2], areas[i]
		if before <= 0 || math.IsNaN(before) || math.IsNaN(after) || math.IsInf(before, 0) || math.IsInf(after, 0) || after >= before*0.85 {
			continue
		}
		// Classify using only the centers known at this segment's confirmation,
		// not a later extension of the current chart's last center.
		trend := divergenceTrend(Zones(lines[:i+1]), prev.From.Index, now.To.Index, top)
		out = append(out, DivergenceSignal{Point: now.To, Top: top, Trend: trend, Known: now.Known, AreaRatio: after/before})
	}
	return out
}

func divergenceTrend(zones []Zone, first, last int, top bool) bool {
	var prev Zone
	count := 0
	for _, z := range zones {
		if z.First < first || z.Last > last {
			continue
		}
		if count > 0 && (top && z.Low <= prev.High || !top && z.High >= prev.Low) {
			return false
		}
		prev = z
		count++
	}
	return count >= 2
}
