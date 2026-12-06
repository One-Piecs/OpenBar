package wave

import (
	"math"
	"slices"
	"strings"
)

var (
	ImpulseLabels    = []string{"1", "2", "3", "4", "5"}
	CorrectionLabels = []string{"A", "B", "C"}
)

// Rule violation codes for machine checks and bilingual formatting.
const (
	ViolationNone           = ""
	ViolationPivotDirection = "pivot_direction"
	ViolationRule1          = "iron_rule_1"
	ViolationRule2          = "iron_rule_2"
	ViolationRule3          = "iron_rule_3"
	ViolationWave3Beyond1   = "wave3_not_beyond_wave1"
)

// ImpulseViolation checks Elliott Wave impulse iron rules over prices[0..5] in direction (+1/-1).
// Mirrors WaveDesk backend/rules.py:impulse_violation.
func ImpulseViolation(prices []float64, direction int, overlap float64) (code, msg string) {
	return ImpulseViolationWithScale(prices, direction, overlap, false)
}

// ImpulseViolationWithScale checks Elliott Wave impulse iron rules in linear or log-price space.
func ImpulseViolationWithScale(prices []float64, direction int, overlap float64, logScale bool) (code, msg string) {
	if direction == 0 {
		return ViolationPivotDirection, "拐点方向与父级结构不符。"
	}
	useLog := logScale
	if useLog {
		for _, x := range prices {
			if x <= 0 || math.IsNaN(x) || math.IsInf(x, 0) {
				useLog = false
				break
			}
		}
	}
	d := float64(direction)
	p := make([]float64, len(prices))
	for i, x := range prices {
		if useLog {
			p[i] = math.Log(x) * d
		} else {
			p[i] = x * d
		}
	}
	if len(p) >= 3 && p[2] < p[0] {
		return ViolationRule1, "铁律 1：2 浪越过 1 浪起点。"
	}
	if len(p) >= 6 && p[3]-p[2] < min(p[1]-p[0], p[5]-p[4]) {
		return ViolationRule2, "铁律 2：3 浪短于 1 浪与 5 浪。"
	}
	if len(p) >= 5 && p[4] < p[1]-overlap*(p[1]-p[0]) {
		return ViolationRule3, "铁律 3：4 浪进入 1 浪区间。"
	}
	if len(p) >= 4 && p[3] <= p[1] {
		return ViolationWave3Beyond1, "3 浪尚未越过 1 浪终点。"
	}
	return ViolationNone, ""
}

// ReadCount sequentially assigns labels from points[0] in direction (+1/-1), stopping on the first violation.
func ReadCount(points []Pivot, direction int, labels []string, overlap float64) Count {
	return ReadCountWithScale(points, direction, labels, overlap, false)
}

// ReadCountWithScale assigns labels from points[0] using linear or log-price rule checks.
func ReadCountWithScale(points []Pivot, direction int, labels []string, overlap float64, logScale bool) Count {
	if len(points) == 0 {
		return Count{Labels: slices.Clone(labels), Direction: direction}
	}
	accepted := []Pivot{points[0]}
	limit := min(len(points)-1, len(labels))
	isImpulse := slices.Equal(labels, ImpulseLabels)
	for i := 1; i <= limit; i++ {
		point := points[i]
		sign := direction
		if i%2 == 0 {
			sign = -direction
		}
		if point.Kind != sign || float64(sign)*(point.Price-accepted[len(accepted)-1].Price) <= 0 {
			return Count{
				Labels:        slices.Clone(labels),
				Points:        accepted,
				Direction:     direction,
				ViolationCode: ViolationPivotDirection,
				Violation:     "拐点方向与父级结构不符。",
			}
		}
		if isImpulse {
			prices := make([]float64, len(accepted)+1)
			for k, ap := range accepted {
				prices[k] = ap.Price
			}
			prices[len(accepted)] = point.Price
			if code, msg := ImpulseViolationWithScale(prices, direction, overlap, logScale); code != ViolationNone {
				return Count{
					Labels:        slices.Clone(labels),
					Points:        accepted,
					Direction:     direction,
					ViolationCode: code,
					Violation:     msg,
				}
			}
		}
		accepted = append(accepted, point)
	}
	return Count{
		Labels:    slices.Clone(labels),
		Points:    accepted,
		Direction: direction,
	}
}

// RootCandidates evaluates root impulse counts and completed-impulse + ABC corrections,
// sorted stably by longest valid completion descending.
func RootCandidates(pivots []Pivot, overlap float64, valid func(Count) bool) []Count {
	return RootCandidatesWithScale(pivots, overlap, false, valid)
}

// RootCandidatesWithScale evaluates root counts using linear or log-price rule checks.
func RootCandidatesWithScale(pivots []Pivot, overlap float64, logScale bool, valid func(Count) bool) []Count {
	if len(pivots) == 0 {
		return nil
	}
	if valid == nil {
		valid = func(Count) bool { return true }
	}
	type scored struct {
		score int
		count Count
	}
	var candidates []scored

	maxSize := min(len(pivots), 5)
	for size := 1; size <= maxSize; size++ {
		tail := pivots[len(pivots)-size:]
		sample := ReadCountWithScale(tail, -tail[0].Kind, ImpulseLabels, overlap, logScale)
		if sample.Violation == "" && valid(sample) {
			candidates = append(candidates, scored{score: sample.Done(), count: sample})
		}
	}
	// Only count ABC after an actual, rules-valid completed five-wave sequence.
	for done := 0; done < 3; done++ {
		need := 6 + done
		if len(pivots) < need {
			continue
		}
		tail := pivots[len(pivots)-need:]
		impulse := ReadCountWithScale(tail[:6], -tail[0].Kind, ImpulseLabels, overlap, logScale)
		if impulse.Violation == "" && impulse.Done() == 5 && valid(impulse) {
			correction := ReadCountWithScale(tail[5:], -impulse.Direction, CorrectionLabels, 0, logScale)
			if correction.Violation == "" {
				candidates = append(candidates, scored{score: 5 + correction.Done(), count: correction})
			}
		}
	}
	slices.SortStableFunc(candidates, func(a, b scored) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	out := make([]Count, len(candidates))
	for i, c := range candidates {
		out[i] = c.count
	}
	return out
}

// ActiveBoundary computes the primary invalidation boundary for the currently developing wave leg.
func ActiveBoundary(count Count, level Degree, overlap float64) Boundary {
	return ActiveBoundaryWithScale(count, level, overlap, false)
}

// ActiveBoundaryWithScale computes the primary invalidation boundary in linear or log-price space.
func ActiveBoundaryWithScale(count Count, level Degree, overlap float64, logScale bool) Boundary {
	points := count.Points
	d := count.Direction
	n := count.Done()
	origin := points[len(points)-1]
	side := "below"
	if d <= 0 {
		side = "above"
	}

	var levelPrice float64
	var reasonCode, reason string
	if slices.Equal(count.Labels, ImpulseLabels) {
		switch {
		case n == 1:
			levelPrice = points[0].Price
			reasonCode = "wave2_origin"
			reason = "2 浪不得越过 1 浪起点"
		case n == 3:
			if logScale && points[0].Price > 0 && points[1].Price > 0 {
				w1Span := math.Abs(math.Log(points[1].Price) - math.Log(points[0].Price))
				levelPrice = points[1].Price * math.Exp(-float64(d)*overlap*w1Span)
			} else {
				slack := overlap * math.Abs(points[1].Price-points[0].Price)
				levelPrice = points[1].Price - float64(d)*slack
			}
			reasonCode = "wave4_overlap"
			reason = "4 浪重叠边界"
		default:
			levelPrice = origin.Price
			reasonCode = "impulse_origin"
			reason = "推动浪起点"
			if n == 4 {
				capPrice := 0.0
				hasCap := false
				if logScale && points[0].Price > 0 && points[1].Price > 0 && points[2].Price > 0 && points[3].Price > 0 && origin.Price > 0 {
					w1Len := math.Abs(math.Log(points[1].Price) - math.Log(points[0].Price))
					w3Len := math.Abs(math.Log(points[3].Price) - math.Log(points[2].Price))
					if w3Len < w1Len {
						capPrice = origin.Price * math.Exp(float64(d)*w3Len)
						hasCap = capPrice > 0
					}
				} else {
					w1Len := math.Abs(points[1].Price - points[0].Price)
					w3Len := math.Abs(points[3].Price - points[2].Price)
					if w3Len < w1Len {
						capPrice = origin.Price + float64(d)*w3Len
						hasCap = capPrice > 0
					}
				}
				if hasCap {
					// When W3 is already shorter than W1, W5 may only equal or be shorter than W3.
					capSide := "above"
					if d <= 0 {
						capSide = "below"
					}
					return Boundary{
						Price:         capPrice,
						Breach:        capSide,
						Level:         level,
						ReasonCode:    "wave5_cap",
						Reason:        "5 浪长度上限，防止 3 浪成为最短",
						EffectiveFrom: origin.Time,
						EffectiveTime: origin.EventTime,
					}
				}
			}
		}
	} else if n == 1 {
		levelPrice = points[0].Price
		reasonCode = "waveB_origin"
		reason = "主方案 B 浪越过 A 浪起点时切换计数"
	} else {
		levelPrice = origin.Price
		reasonCode = "correction_origin"
		reason = "当前 A/C 浪起点"
	}
	return Boundary{
		Price:         levelPrice,
		Breach:        side,
		Level:         level,
		ReasonCode:    reasonCode,
		Reason:        reason,
		EffectiveFrom: origin.Time,
		EffectiveTime: origin.EventTime,
	}
}

// BoundsFor returns all structural invalidation boundaries for count at level,
// including the origin lower bound when ActiveBoundary carries a Wave 5 cap.
func BoundsFor(count Count, level Degree, overlap float64) []Boundary {
	return BoundsForWithScale(count, level, overlap, false)
}

// BoundsForWithScale returns all structural invalidation boundaries in linear or log-price space.
func BoundsForWithScale(count Count, level Degree, overlap float64, logScale bool) []Boundary {
	main := ActiveBoundaryWithScale(count, level, overlap, logScale)
	bounds := []Boundary{main}
	if strings.Contains(main.Reason, "长度上限") || main.ReasonCode == "wave5_cap" {
		origin := count.Points[len(count.Points)-1]
		side := "below"
		if count.Direction <= 0 {
			side = "above"
		}
		bounds = append(bounds, Boundary{
			Price:         origin.Price,
			Breach:        side,
			Level:         level,
			ReasonCode:    "wave5_origin",
			Reason:        "5 浪起点",
			EffectiveFrom: origin.Time,
			EffectiveTime: origin.EventTime,
		})
	}
	return bounds
}

func countKey(points []Pivot) string {
	var b strings.Builder
	b.Grow(len(points) * 16)
	for i, p := range points {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(p.Time)
	}
	return b.String()
}

// ChildCandidates builds valid subwave counts keeping points[0] as the parent anchor
// while allowing minor intermediate swings to be skipped as subdivisions.
func ChildCandidates(points []Pivot, direction int, labels []string, overlap float64) []Count {
	return ChildCandidatesWithScale(points, direction, labels, overlap, false)
}

// ChildCandidatesWithScale builds valid subwave counts using linear or log-price rule checks.
func ChildCandidatesWithScale(points []Pivot, direction int, labels []string, overlap float64, logScale bool) []Count {
	if len(points) == 0 || len(labels) == 0 {
		return nil
	}
	isImpulse := slices.Equal(labels, ImpulseLabels)
	buckets := make([][]Count, len(labels)+1)
	buckets[0] = []Count{{Labels: slices.Clone(labels), Points: []Pivot{points[0]}, Direction: direction}}

	originPrice := points[0].Price
	for _, point := range points[1:] {
		for depth := len(labels) - 1; depth >= 0; depth-- {
			expected := direction
			if depth%2 != 0 {
				expected = -direction
			}
			if point.Kind != expected {
				continue
			}
			for _, prev := range buckets[depth] {
				anchor := prev.Points[len(prev.Points)-1]
				if float64(expected)*(point.Price-anchor.Price) <= 0 {
					continue
				}
				seq := make([]Pivot, len(prev.Points)+1)
				copy(seq, prev.Points)
				seq[len(prev.Points)] = point
				if isImpulse {
					prices := make([]float64, len(seq))
					for k, sp := range seq {
						prices[k] = sp.Price
					}
					if code, _ := ImpulseViolationWithScale(prices, direction, overlap, logScale); code != ViolationNone {
						continue
					}
				}
				buckets[depth+1] = append(buckets[depth+1], Count{
					Labels:    slices.Clone(labels),
					Points:    seq,
					Direction: direction,
				})
			}

			candidates := buckets[depth+1]
			if len(candidates) <= 1 {
				continue
			}
			recent := slices.Clone(candidates)
			slices.SortStableFunc(recent, func(a, b Count) int {
				ta, tb := a.Points[len(a.Points)-1].Time, b.Points[len(b.Points)-1].Time
				if ta > tb {
					return -1
				}
				if ta < tb {
					return 1
				}
				return 0
			})
			if len(recent) > 12 {
				recent = recent[:12]
			}

			broad := slices.Clone(candidates)
			slices.SortStableFunc(broad, func(a, b Count) int {
				da := math.Abs(priceDelta(a.Points[len(a.Points)-1].Price, originPrice, logScale))
				db := math.Abs(priceDelta(b.Points[len(b.Points)-1].Price, originPrice, logScale))
				if da > db {
					return -1
				}
				if da < db {
					return 1
				}
				return 0
			})
			if len(broad) > 8 {
				broad = broad[:8]
			}

			// Preserve Python dict insertion order across recent + broad while deduplicating by pivot times.
			seen := make(map[string]int, len(recent)+len(broad))
			unique := make([]Count, 0, len(recent)+len(broad))
			for _, list := range [][]Count{recent, broad} {
				for _, c := range list {
					k := countKey(c.Points)
					if idx, ok := seen[k]; ok {
						unique[idx] = c
					} else {
						seen[k] = len(unique)
						unique = append(unique, c)
					}
				}
			}
			buckets[depth+1] = unique
		}
	}

	var out []Count
	for depth := len(buckets) - 1; depth >= 1; depth-- {
		out = append(out, buckets[depth]...)
	}
	return out
}
