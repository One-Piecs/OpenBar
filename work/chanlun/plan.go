package chanlun

import (
	"math"

	"candle/market"
)

// Plan is a frozen model plan, updated only by subsequent closed bars.
type Plan struct {
	Long                                                      bool
	EntryLow, EntryHigh, Trigger, Stop, Target1, Target2, Atr float64
	Generated, Through                                        int64
	GeneratedIndex, AnchorIndex                               int
	AnchorTime                                                int64
	PreviousClose                                             float64
	Evaluated                                                 int
	Status                                                    string
}

func NewPlan(bars []market.Bar, chart Chart, long bool) Plan {
	last := bars[len(bars)-1]
	var atr float64
	start := max(0, len(bars)-14)
	for i := start; i < len(bars); i++ {
		b := bars[i]
		prev := b.O
		if i > 0 {
			prev = bars[i-1].C
		}
		atr += max(b.H-b.L, math.Abs(b.H-prev), math.Abs(b.L-prev))
	}
	atr /= float64(len(bars) - start)
	vol := max(last.C*.002, min(atr, last.C*.1))
	type level struct {
		point Point
		valid bool
	}
	var high, low level
	add := func(p Point) {
		if p.Index < len(bars)-1-24 || p.Index >= len(bars) {
			return
		}
		if p.Price >= last.C+vol*.15 && p.Price <= last.C+vol*2 && (!high.valid || p.Price < high.point.Price || p.Price == high.point.Price && p.Index > high.point.Index) {
			high = level{p, true}
		}
		if p.Price <= last.C-vol*.15 && p.Price >= last.C-vol*2 && (!low.valid || p.Price > low.point.Price || p.Price == low.point.Price && p.Index > low.point.Index) {
			low = level{p, true}
		}
	}
	for _, f := range chart.Pivots {
		if f.Known < len(bars) {
			add(f.Point)
		}
	}
	for _, p := range chart.Pens {
		if p.Confirmed && p.Known < len(bars) {
			add(p.From)
			add(p.To)
		}
	}
	recent := bars[max(0, len(bars)-8):]
	minHigh, maxLow, minLow, maxHigh := recent[0].H, recent[0].L, recent[0].L, recent[0].H
	for _, b := range recent {
		minHigh = min(minHigh, b.H)
		maxLow = max(maxLow, b.L)
		minLow = min(minLow, b.L)
		maxHigh = max(maxHigh, b.H)
	}
	chosen, opposite := high, low
	if !long {
		chosen, opposite = low, high
	}
	boundary := min(max(last.C+vol*.65, minHigh), last.C+vol*1.2)
	oppositeBoundary := minLow
	if !long {
		boundary = max(min(last.C-vol*.65, maxLow), last.C-vol*1.2)
		oppositeBoundary = maxHigh
	}
	if chosen.valid {
		boundary = chosen.point.Price
	}
	if opposite.valid {
		oppositeBoundary = opposite.point.Price
	}
	p := Plan{Long: long, Atr: atr, Generated: last.T, Through: last.T, GeneratedIndex: len(bars) - 1, AnchorIndex: len(bars) - 1, AnchorTime: last.T, PreviousClose: last.C, Status: "waiting"}
	if chosen.valid {
		p.AnchorIndex = chosen.point.Index
		p.AnchorTime = bars[p.AnchorIndex].T
	}
	if long {
		p.Trigger = boundary + vol*.1
		p.EntryLow = p.Trigger
		p.EntryHigh = p.Trigger + vol*.25
		p.Stop = max(p.EntryLow-vol*2, min(p.EntryLow-vol*.8, oppositeBoundary-vol*.15))
		risk := p.EntryHigh - p.Stop
		p.Target1 = p.EntryHigh + risk*1.5
		p.Target2 = p.EntryHigh + risk*2.5
	} else {
		p.Trigger = boundary - vol*.1
		p.EntryHigh = p.Trigger
		p.EntryLow = p.Trigger - vol*.25
		p.Stop = min(p.EntryLow*1.3, min(p.EntryHigh+vol*2, max(p.EntryHigh+vol*.8, oppositeBoundary+vol*.15)))
		risk := p.Stop - p.EntryLow
		p.Target1 = p.EntryLow - risk*1.5
		p.Target2 = p.EntryLow - risk*2.5
	}
	return p
}

func (p *Plan) Advance(b market.Bar) {
	if b.T <= p.Through || p.Status == "invalidated" || p.Status == "target" {
		return
	}
	p.Evaluated++
	p.Through = b.T
	stopped := p.Long && b.L <= p.Stop || !p.Long && b.H >= p.Stop
	t1 := p.Long && b.H >= p.Target1 || !p.Long && b.L <= p.Target1
	t2 := p.Long && b.H >= p.Target2 || !p.Long && b.L <= p.Target2
	crossed := p.Long && p.PreviousClose < p.Trigger && b.C >= p.Trigger || !p.Long && p.PreviousClose > p.Trigger && b.C <= p.Trigger
	inside := b.C >= p.EntryLow && b.C <= p.EntryHigh
	if p.Status == "triggered" {
		if stopped {
			p.Status = "invalidated"
		} else if t2 {
			p.Status = "target"
		}
	} else if stopped || crossed && !inside || t1 || t2 {
		p.Status = "invalidated"
	} else if crossed && inside {
		p.Status = "triggered"
	} else if p.Evaluated >= 12 {
		p.Status = "invalidated"
	}
	p.PreviousClose = b.C
}

// RebuildPlans evaluates successive plans from historical prefixes. Each
// replacement begins on the bar that ended the preceding plan.
func RebuildPlans(bars []market.Bar, old bool) [2]Plan {
	var plans [2]Plan
	if len(bars) < 3 {
		return plans
	}
	for side := range plans {
		position := 2
		for position < len(bars) {
			prefix := bars[:position+1]
			plan := NewPlan(prefix, Analyze(prefix, old), side == 0)
			for j := position + 1; j < len(bars); j++ {
				plan.Advance(bars[j])
				if plan.Status == "target" || plan.Status == "invalidated" {
					position = j
					break
				}
			}
			plans[side] = plan
			if plan.Status != "target" && plan.Status != "invalidated" {
				break
			}
		}
	}
	return plans
}

// ResumePlans keeps active frozen plans when a rolling history still
// contains the last completed candle used to evaluate them.
func ResumePlans(bars []market.Bar, old bool, previous [2]Plan, last market.Bar, previousBars []market.Bar) ([2]Plan, bool) {
	var result [2]Plan
	position := -1
	for i := range bars {
		if bars[i].T == last.T {
			position = i
			break
		}
	}
	if position < 0 || bars[position] != last || position >= len(bars) {
		return result, false
	}
	// A correction in the overlapping history invalidates the earlier snapshot.
	oldIndex := len(previousBars) - 1
	for newIndex := position; newIndex >= 0 && oldIndex >= 0; newIndex-- {
		if bars[newIndex] != previousBars[oldIndex] {
			return result, false
		}
		oldIndex--
	}

	for side, saved := range previous {
		if saved.Status == "" || saved.Through != last.T || saved.Long != (side == 0) {
			return result, false
		}
		plan := saved
		plan.GeneratedIndex = -1
		plan.AnchorIndex = -1
		for i := range bars {
			if bars[i].T == plan.Generated {
				plan.GeneratedIndex = i
			}
			if bars[i].T == plan.AnchorTime {
				plan.AnchorIndex = i
			}
		}
		for j := position + 1; j < len(bars); j++ {
			plan.Advance(bars[j])
			if plan.Status == "invalidated" || plan.Status == "target" {
				prefix := bars[:j+1]
				plan = NewPlan(prefix, Analyze(prefix, old), side == 0)
			}
		}
		result[side] = plan
	}
	return result, true
}
