package main

import (
	"math"

	"candle/market"
)

// chanPlan is a frozen model plan, updated only by subsequent closed bars.
type chanPlan struct {
	long                                                      bool
	entryLow, entryHigh, trigger, stop, target1, target2, atr float64
	generated, through                                        int64
	generatedIndex, anchorIndex                               int
	anchorTime                                                int64
	previousClose                                             float64
	evaluated                                                 int
	status                                                    string
}

func newChanPlan(bars []market.Bar, chart chanChart, long bool) chanPlan {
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
		point chanPoint
		valid bool
	}
	var high, low level
	add := func(p chanPoint) {
		if p.i < len(bars)-1-24 || p.i >= len(bars) {
			return
		}
		if p.price >= last.C+vol*.15 && p.price <= last.C+vol*2 && (!high.valid || p.price < high.point.price || p.price == high.point.price && p.i > high.point.i) {
			high = level{p, true}
		}
		if p.price <= last.C-vol*.15 && p.price >= last.C-vol*2 && (!low.valid || p.price > low.point.price || p.price == low.point.price && p.i > low.point.i) {
			low = level{p, true}
		}
	}
	for _, f := range chart.pivots {
		if f.known < len(bars) {
			add(f.chanPoint)
		}
	}
	for _, p := range chart.pens {
		if p.confirmed && p.known < len(bars) {
			add(p.from)
			add(p.to)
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
		boundary = chosen.point.price
	}
	if opposite.valid {
		oppositeBoundary = opposite.point.price
	}
	p := chanPlan{long: long, atr: atr, generated: last.T, through: last.T, generatedIndex: len(bars) - 1, anchorIndex: len(bars) - 1, anchorTime: last.T, previousClose: last.C, status: "waiting"}
	if chosen.valid {
		p.anchorIndex = chosen.point.i
		p.anchorTime = bars[p.anchorIndex].T
	}
	if long {
		p.trigger = boundary + vol*.1
		p.entryLow = p.trigger
		p.entryHigh = p.trigger + vol*.25
		p.stop = max(p.entryLow-vol*2, min(p.entryLow-vol*.8, oppositeBoundary-vol*.15))
		risk := p.entryHigh - p.stop
		p.target1 = p.entryHigh + risk*1.5
		p.target2 = p.entryHigh + risk*2.5
	} else {
		p.trigger = boundary - vol*.1
		p.entryHigh = p.trigger
		p.entryLow = p.trigger - vol*.25
		p.stop = min(p.entryLow*1.3, min(p.entryHigh+vol*2, max(p.entryHigh+vol*.8, oppositeBoundary+vol*.15)))
		risk := p.stop - p.entryLow
		p.target1 = p.entryLow - risk*1.5
		p.target2 = p.entryLow - risk*2.5
	}
	return p
}

func (p *chanPlan) advance(b market.Bar) {
	if b.T <= p.through || p.status == "invalidated" || p.status == "target" {
		return
	}
	p.evaluated++
	p.through = b.T
	stopped := p.long && b.L <= p.stop || !p.long && b.H >= p.stop
	t1 := p.long && b.H >= p.target1 || !p.long && b.L <= p.target1
	t2 := p.long && b.H >= p.target2 || !p.long && b.L <= p.target2
	crossed := p.long && p.previousClose < p.trigger && b.C >= p.trigger || !p.long && p.previousClose > p.trigger && b.C <= p.trigger
	inside := b.C >= p.entryLow && b.C <= p.entryHigh
	if p.status == "triggered" {
		if stopped {
			p.status = "invalidated"
		} else if t2 {
			p.status = "target"
		}
	} else if stopped || crossed && !inside || t1 || t2 {
		p.status = "invalidated"
	} else if crossed && inside {
		p.status = "triggered"
	} else if p.evaluated >= 12 {
		p.status = "invalidated"
	}
	p.previousClose = b.C
}

// rebuildChanPlans evaluates successive plans from historical prefixes. Each
// replacement begins on the bar that ended the preceding plan.
func rebuildChanPlans(bars []market.Bar, old bool) [2]chanPlan {
	var plans [2]chanPlan
	if len(bars) < 3 {
		return plans
	}
	for side := range plans {
		position := 2
		for position < len(bars) {
			prefix := bars[:position+1]
			plan := newChanPlan(prefix, analyzeChan(prefix, old), side == 0)
			for j := position + 1; j < len(bars); j++ {
				plan.advance(bars[j])
				if plan.status == "target" || plan.status == "invalidated" {
					position = j
					break
				}
			}
			plans[side] = plan
			if plan.status != "target" && plan.status != "invalidated" {
				break
			}
		}
	}
	return plans
}

// chanBarsHash detects corrections within the loaded history as well as appends.
func chanBarsHash(bars []market.Bar) uint64 {
	h := uint64(14695981039346656037)
	for _, b := range bars {
		for _, v := range []uint64{uint64(b.T), math.Float64bits(b.O), math.Float64bits(b.H), math.Float64bits(b.L), math.Float64bits(b.C), math.Float64bits(b.V)} {
			h = (h ^ v) * 1099511628211
		}
		h=(h^uint64(len(b.Session)))*1099511628211
		for i:=0;i<len(b.Session);i++{h=(h^uint64(b.Session[i]))*1099511628211}
	}
	return h
}

// resumeChanPlans keeps active frozen plans when a rolling history still
// contains the last completed candle used to evaluate them.
func resumeChanPlans(bars []market.Bar, old bool, previous [2]chanPlan, last market.Bar, previousBars []market.Bar) ([2]chanPlan, bool) {
	var result [2]chanPlan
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
		if saved.status == "" || saved.through != last.T || saved.long != (side == 0) {
			return result, false
		}
		plan := saved
		plan.generatedIndex = -1
		plan.anchorIndex = -1
		for i := range bars {
			if bars[i].T == plan.generated {
				plan.generatedIndex = i
			}
			if bars[i].T == plan.anchorTime {
				plan.anchorIndex = i
			}
		}
		for j := position + 1; j < len(bars); j++ {
			plan.advance(bars[j])
			if plan.status == "invalidated" || plan.status == "target" {
				prefix := bars[:j+1]
				plan = newChanPlan(prefix, analyzeChan(prefix, old), side == 0)
			}
		}
		result[side] = plan
	}
	return result, true
}
