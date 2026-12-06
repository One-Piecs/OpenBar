package wave

import (
	"fmt"
	"math"
)

// PriceSliceProvider supplies historical price slices strictly filtered for causal validation.
type PriceSliceProvider interface {
	PriceSlice(level Degree, start, end string, closedOnly bool) []PriceBar
	FirstHourDay() (string, bool)
}

// Crossed scans observed prices after each boundary's effective time and returns
// the earliest boundary violation, or nil if no boundary was breached.
func Crossed(m PriceSliceProvider, bounds []Boundary, closedOnly bool, level Degree) *BreachInfo {
	if m == nil || len(bounds) == 0 {
		return nil
	}
	var first *BreachInfo
	firstHourDay, hasHourly := m.FirstHourDay()

	for _, bound := range bounds {
		if level.IsHourly() && len(bound.EffectiveFrom) == 10 && hasHourly {
			// Retain earlier daily breaches outside the rolling hourly archive.
			historic := m.PriceSlice(Degree1D, bound.EffectiveFrom, "", true)
			breachedPrior := false
			for _, row := range historic {
				if row.Time >= firstHourDay {
					break
				}
				if bound.Breached(row.Low, row.High) {
					item := BreachInfo{
						Boundary:   bound,
						Date:       row.Time,
						BreachTime: row.TimeMs,
					}
					if first == nil || item.Date < first.Date {
						cp := item
						first = &cp
					}
					breachedPrior = true
					break
				}
			}
			if breachedPrior {
				continue
			}
		}

		subset := m.PriceSlice(level, bound.EffectiveFrom, "", closedOnly)
		for _, row := range subset {
			if bound.Breached(row.Low, row.High) {
				item := BreachInfo{
					Boundary:   bound,
					Date:       row.Time,
					BreachTime: row.TimeMs,
				}
				if first == nil || item.Date < first.Date {
					cp := item
					first = &cp
				}
				break
			}
		}
	}
	return first
}

// CompletedLegsViolation verifies that skipping intermediate lower-degree extremes
// does not mask an actual structural boundary breach inside any completed wave leg.
func CompletedLegsViolation(m PriceSliceProvider, count Count, overlap float64, level Degree) (code, msg string) {
	return CompletedLegsViolationWithScale(m, count, overlap, level, false)
}

// CompletedLegsViolationWithScale verifies completed wave leg boundaries in linear or log-price space.
func CompletedLegsViolationWithScale(m PriceSliceProvider, count Count, overlap float64, level Degree, logScale bool) (code, msg string) {
	if m == nil || len(count.Labels) != len(ImpulseLabels) {
		return "", ""
	}
	for i := range count.Labels {
		if count.Labels[i] != ImpulseLabels[i] {
			return "", ""
		}
	}
	done := count.Done()
	closedOnly := level.IsHourly()
	for i := 1; i <= done; i++ {
		start, end := count.Points[i-1], count.Points[i]
		segment := m.PriceSlice(level, start.Time, end.Time, closedOnly)
		if len(segment) == 0 {
			continue
		}
		minLow := math.Inf(1)
		maxHigh := math.Inf(-1)
		for _, row := range segment {
			if row.Low < minLow {
				minLow = row.Low
			}
			if row.High > maxHigh {
				maxHigh = row.High
			}
		}
		prefix := Count{
			Labels:    count.Labels,
			Points:    count.Points[:i],
			Direction: count.Direction,
		}
		for _, rule := range BoundsForWithScale(prefix, Degree("validation"), overlap, logScale) {
			if !rule.Breached(minLow, maxHigh) {
				continue
			}
			title := "推动浪起点失效"
			code := ViolationPivotDirection
			switch i {
			case 2:
				title = "铁律 1"
				code = ViolationRule1
			case 4:
				title = "铁律 3"
				code = ViolationRule3
			case 5:
				if rule.ReasonCode == "wave5_cap" {
					title = "铁律 2"
					code = ViolationRule2
				}
			}
			return code, fmt.Sprintf("%s：第 %d 浪期间穿越了结构边界（%s）。", title, i, rule.Reason)
		}
	}
	return "", ""
}
