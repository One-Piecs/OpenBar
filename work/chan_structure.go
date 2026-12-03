package main

import (
	"candle/market"
	"math"
)

// Points retain raw chart indices after inclusion processing.
type chanPoint struct {
	i     int
	price float64
}
type chanRange struct{ low, high chanPoint }
type chanPivot struct {
	chanPoint
	top           bool
	merged, known int
}
type chanLeg struct {
	from, to  chanPoint
	span      chanRange
	known     int
	confirmed bool
}
type chanZone struct {
	broken      bool
	candidate   *chanPoint
	first, last int
	low, high   float64
}
type chanChart struct {
	pivots                 []chanPivot
	pens, segments         []chanLeg
	penZones, segmentZones []chanZone
}

func (r chanRange) contains(s chanRange) bool {
	return r.low.price <= s.low.price && r.high.price >= s.high.price || s.low.price <= r.low.price && s.high.price >= r.high.price
}
func (r chanRange) overlaps(s chanRange) bool {
	return max(r.low.price, s.low.price) <= min(r.high.price, s.high.price)
}
func (r chanRange) merge(s chanRange, up bool) chanRange {
	if (up && s.high.price >= r.high.price) || (!up && s.high.price <= r.high.price) {
		r.high = s.high
	}
	if (up && s.low.price >= r.low.price) || (!up && s.low.price <= r.low.price) {
		r.low = s.low
	}
	return r
}
func chanTurn(a, b, c chanRange, top bool) bool {
	if top {
		return b.high.price > max(a.high.price, c.high.price) && b.low.price > max(a.low.price, c.low.price)
	}
	return b.high.price < min(a.high.price, c.high.price) && b.low.price < min(a.low.price, c.low.price)
}
func chanFractals(bars []market.Bar) []chanPivot {
	type mergedBar struct {
		chanRange
		end int
	}
	var merged []mergedBar
	var firstClose float64
	var prevTime int64
	for i, b := range bars {
		if !(b.L > 0 && b.L <= min(b.O, b.C) && b.H >= max(b.O, b.C) && b.V >= 0) || math.IsInf(b.H, 0) || math.IsInf(b.V, 0) || len(merged) > 0 && b.T <= prevTime {
			continue
		}
		prevTime = b.T
		r := chanRange{chanPoint{i, b.L}, chanPoint{i, b.H}}
		n := len(merged)
		if n == 0 {
			firstClose = b.C
		}
		if n > 0 && merged[n-1].contains(r) {
			up := b.C >= firstClose
			if n > 1 {
				up = merged[n-1].high.price > merged[n-2].high.price
			}
			merged[n-1] = mergedBar{merged[n-1].merge(r, up), i}
		} else {
			merged = append(merged, mergedBar{r, i})
		}
	}
	var fs []chanPivot
	for i := 1; i+1 < len(merged); i++ {
		a, b, c := merged[i-1], merged[i], merged[i+1]
		top := chanTurn(a.chanRange, b.chanRange, c.chanRange, true)
		if !top && !chanTurn(a.chanRange, b.chanRange, c.chanRange, false) {
			continue
		}
		p := b.low
		if top {
			p = b.high
		}
		fs = append(fs, chanPivot{p, top, i, c.end})
	}
	return fs
}
func chanPens(fs []chanPivot, old bool) []chanLeg {
	var pivots []chanPivot
	for _, f := range fs {
		n := len(pivots)
		if n == 0 {
			pivots = append(pivots, f)
			continue
		}
		last := pivots[n-1]
		if last.top == f.top {
			if f.top && f.price >= last.price || !f.top && f.price <= last.price {
				pivots[n-1] = f
			}
			continue
		}
		if f.merged-last.merged < 3 || f.i-last.i < 4 || old && f.merged-last.merged < 4 {
			continue
		}
		if f.top && f.price > last.price || !f.top && f.price < last.price {
			pivots = append(pivots, f)
		}
	}
	var pens []chanLeg
	for i := 1; i < len(pivots); i++ {
		a, b := pivots[i-1], pivots[i]
		r := chanRange{a.chanPoint, b.chanPoint}
		if !b.top {
			r = chanRange{b.chanPoint, a.chanPoint}
		}
		known := b.known
		confirmed := i+1 < len(pivots)
		if confirmed {
			known = pivots[i+1].known
		}
		pens = append(pens, chanLeg{a.chanPoint, b.chanPoint, r, known, confirmed})
	}
	return pens
}

func chanFeatures(fs []chanRange, next chanRange, up bool) []chanRange {
	n := len(fs)
	if n == 0 || !fs[n-1].contains(next) {
		return append(fs, next)
	}
	if n > 1 {
		up = fs[n-1].high.price > fs[n-2].high.price
	}
	fs[n-1] = fs[n-1].merge(next, up)
	return fs
}
func chanTriple(lines []chanLeg) (float64, float64) {
	a, b, c := lines[0].span, lines[1].span, lines[2].span
	return max(a.low.price, b.low.price, c.low.price), min(a.high.price, b.high.price, c.high.price)
}
func chanExtent(lines []chanLeg) chanRange {
	r := lines[0].span
	for _, l := range lines[1:] {
		if l.span.low.price < r.low.price {
			r.low = l.span.low
		}
		if l.span.high.price > r.high.price {
			r.high = l.span.high
		}
	}
	return r
}
func chanReverse(lines []chanLeg, end int, up bool) int {
	var fs []chanRange
	for j := end + 1; j < len(lines); j += 2 {
		fs = chanFeatures(fs, lines[j].span, up)
		n := len(fs)
		if n >= 3 && chanTurn(fs[n-3], fs[n-2], fs[n-1], up) {
			return j
		}
	}
	return -1
}

// Search both feature-sequence cases and the strong three-pen reversal.
// Choose the earliest knowable valid turn, with the earlier endpoint on ties.
func chanSegmentEnd(lines []chanLeg, start int, first bool, positions map[int]int) (end, known int) {
	end, known = -1, len(lines)
	anchor := lines[start].from.price
	up := lines[start].to.price > anchor
	accept := func(e, k int) {
		if k > known || k == known && e >= end {
			return
		}
		p := lines[e].from.price
		r := chanExtent(lines[start:e])
		if up && (p <= anchor || r.high.price > p || first && r.low.price < anchor) || !up && (p >= anchor || r.low.price < p || first && r.high.price > anchor) {
			return
		}
		end, known = e, k
	}
	var fs []chanRange
	for j := start + 1; j < len(lines) && j <= known; j += 2 {
		fs = chanFeatures(fs, lines[j].span, up)
		n := len(fs)
		if n < 3 || !chanTurn(fs[n-3], fs[n-2], fs[n-1], up) {
			continue
		}
		mid := fs[n-2]
		pivot := mid.low
		if up {
			pivot = mid.high
		}
		e, ok := positions[pivot.i]
		if !ok || e < start+3 || (e-start)%2 != 1 {
			continue
		}
		if fs[n-3].overlaps(mid) {
			accept(e, j)
			continue
		}
		k := chanReverse(lines, e, !up)
		if k >= 0 && k <= known {
			r := chanExtent(lines[e : k+1])
			if up && r.high.price <= pivot.price || !up && r.low.price >= pivot.price {
				accept(e, k)
			}
		}
	}
	for e := start + 3; e+2 < len(lines) && e+2 <= known; e += 2 {
		a, c, prior := lines[e], lines[e+2], lines[e-2].span
		strong := up && a.to.price < prior.low.price && c.to.price < a.to.price || !up && a.to.price > prior.high.price && c.to.price > a.to.price
		if strong {
			lo, hi := chanTriple(lines[e:])
			if lo <= hi {
				accept(e, e+2)
			}
		}
	}
	return
}
func chanDeveloping(lines []chanLeg, start int) chanLeg {
	best := start
	up := lines[start].to.price > lines[start].from.price
	for j := start + 2; j < len(lines); j += 2 {
		if up && lines[j].to.price > lines[best].to.price || !up && lines[j].to.price < lines[best].to.price {
			best = j
		}
	}
	return chanLeg{lines[start].from, lines[best].to, chanExtent(lines[start : best+1]), lines[len(lines)-1].known, false}
}
func chanSegments(lines []chanLeg) []chanLeg {
	if len(lines) > 0 && !lines[len(lines)-1].confirmed {
		lines = lines[:len(lines)-1]
	}
	positions := make(map[int]int, len(lines))
	for j, l := range lines {
		positions[l.from.i] = j
	}
	start, bestKnown := -1, len(lines)
	var provisional []chanLeg
	for i := 0; i+2 < len(lines) && i+2 < bestKnown; i++ {
		lo, hi := chanTriple(lines[i:])
		if lo > hi {
			continue
		}
		_, known := chanSegmentEnd(lines, i, true, positions)
		if known < bestKnown {
			start, bestKnown = i, known
		}
		if start < 0 && len(provisional) == 0 {
			leg := chanDeveloping(lines, i)
			if leg.to.price > leg.from.price && leg.span.low.price >= leg.from.price || leg.to.price < leg.from.price && leg.span.high.price <= leg.from.price {
				provisional = []chanLeg{leg}
			}
		}
	}
	if start < 0 {
		return provisional
	}
	var out []chanLeg
	for start+2 < len(lines) {
		lo, hi := chanTriple(lines[start:])
		end, known := -1, 0
		if lo <= hi {
			end, known = chanSegmentEnd(lines, start, len(out) == 0, positions)
		}
		if end < 0 {
			out = append(out, chanDeveloping(lines, start))
			break
		}
		at := lines[known].known
		if len(out) > 0 {
			at = max(at, out[len(out)-1].known)
		}
		out = append(out, chanLeg{lines[start].from, lines[end].from, chanExtent(lines[start:end]), at, true})
		start = end
	}
	return out
}

func chanZones(lines []chanLeg) []chanZone {
	if len(lines) > 0 && !lines[len(lines)-1].confirmed {
		lines = lines[:len(lines)-1]
	}
	var zones []chanZone
	for i := 0; i+2 < len(lines); {
		lo, hi := chanTriple(lines[i:])
		if lo >= hi {
			i++
			continue
		}
		j := i + 3
		for j < len(lines) && lines[j].span.high.price >= lo && lines[j].span.low.price <= hi {
			j++
		}
		zone := chanZone{first: lines[i].from.i, last: lines[j-1].to.i, low: lo, high: hi, broken: j < len(lines)}
		if zone.broken {
			retest := lines[j]
			if retest.span.low.price > hi && retest.to.price < retest.from.price || retest.span.high.price < lo && retest.to.price > retest.from.price {
				zone.candidate = new(retest.to)
			}
		}
		zones = append(zones, zone)
		i = j
	}
	return zones
}
func analyzeChan(bars []market.Bar, old bool) chanChart {
	fs := chanFractals(bars)
	pens := chanPens(fs, old)
	segments := chanSegments(pens)
	return chanChart{fs, pens, segments, chanZones(pens), chanZones(segments)}
}
