// Package chanlun implements Chan structure and trend assessment on raw bars.
// It has no dependency on OpenBar's chart state, rendering or data requests.
package chanlun

import (
	"math"
	"sort"

	"candle/market"
)

// Point retains the raw chart index after inclusion processing.
type Point struct {
	Index int
	Price float64
}
type Range struct{ Low, High Point }
type Pivot struct {
	Point
	Top           bool
	Merged, Known int
}
type Leg struct {
	From, To  Point
	Span      Range
	Known     int
	Confirmed bool
}
type Zone struct {
	Broken      bool
	Candidate   *Point
	First, Last int
	Low, High   float64
}
type Chart struct {
	Pivots                 []Pivot
	Pens, Segments         []Leg
	PenZones, SegmentZones []Zone
}

func (r Range) contains(s Range) bool {
	return r.Low.Price <= s.Low.Price && r.High.Price >= s.High.Price || s.Low.Price <= r.Low.Price && s.High.Price >= r.High.Price
}
func (r Range) overlaps(s Range) bool {
	return max(r.Low.Price, s.Low.Price) <= min(r.High.Price, s.High.Price)
}
func (r Range) merge(s Range, up bool) Range {
	if (up && s.High.Price >= r.High.Price) || (!up && s.High.Price <= r.High.Price) {
		r.High = s.High
	}
	if (up && s.Low.Price >= r.Low.Price) || (!up && s.Low.Price <= r.Low.Price) {
		r.Low = s.Low
	}
	return r
}
func chanTurn(a, b, c Range, top bool) bool {
	if top {
		return b.High.Price > max(a.High.Price, c.High.Price) && b.Low.Price > max(a.Low.Price, c.Low.Price)
	}
	return b.High.Price < min(a.High.Price, c.High.Price) && b.Low.Price < min(a.Low.Price, c.Low.Price)
}

type chanMergedBar struct {
	Range
	end int
}

type chanFractalTailVersion struct {
	count int
	tail  chanMergedBar
}

// Preserve the original admission, merge direction and tie handling.
// record observes the exact tail after each accepted raw bar.
func chanMergeBars(bars []market.Bar, record func(int, chanMergedBar)) []chanMergedBar {
	if len(bars) == 0 {
		return nil
	}
	// Merge output is internal; a bounded hint avoids repeated growth.
	merged := make([]chanMergedBar, 0, min(len(bars), 512))
	var firstClose float64
	var prevTime int64
	for i, b := range bars {
		if !(b.L > 0 && b.L <= min(b.O, b.C) &&
			b.H >= max(b.O, b.C) && b.V >= 0) ||
			math.IsInf(b.H, 0) || math.IsInf(b.V, 0) ||
			len(merged) > 0 && b.T <= prevTime {
			continue
		}
		prevTime = b.T
		r := Range{Point{i, b.L}, Point{i, b.H}}
		n := len(merged)
		if n == 0 {
			firstClose = b.C
		}
		if n > 0 && merged[n-1].contains(r) {
			up := b.C >= firstClose
			if n > 1 {
				up = merged[n-1].High.Price > merged[n-2].High.Price
			}
			merged[n-1] = chanMergedBar{merged[n-1].merge(r, up), i}
		} else {
			merged = append(merged, chanMergedBar{r, i})
		}
		if record != nil {
			record(len(merged), merged[len(merged)-1])
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func chanMergedPivot(a, b, c chanMergedBar, i int) (Pivot, bool) {
	top := chanTurn(a.Range, b.Range, c.Range, true)
	if !top && !chanTurn(a.Range, b.Range, c.Range, false) {
		return Pivot{}, false
	}
	p := b.Low
	if top {
		p = b.High
	}
	return Pivot{p, top, i, c.end}, true
}

func chanFractalsFromMerged(merged []chanMergedBar) []Pivot {
	fs := make([]Pivot, 0, len(merged))
	for i := 1; i+1 < len(merged); i++ {
		if p, ok := chanMergedPivot(merged[i-1], merged[i], merged[i+1], i); ok {
			fs = append(fs, p)
		}
	}
	if len(fs) == 0 {
		return nil
	}
	return fs
}

func Fractals(bars []market.Bar) []Pivot {
	return chanFractalsFromMerged(chanMergeBars(bars, nil))
}

// Immutable, analysis-local prefix index.
// Historical tails are values, not aliases into the final merged slice.
type chanFractalPrefixIndex struct {
	merged []chanMergedBar
	tails  []chanFractalTailVersion
	pivots []Pivot
}

func newChanFractalPrefixIndex(bars []market.Bar) *chanFractalPrefixIndex {
	idx := &chanFractalPrefixIndex{
		tails: make([]chanFractalTailVersion, 0, len(bars)),
	}
	idx.merged = chanMergeBars(bars, func(n int, tail chanMergedBar) {
		idx.tails = append(idx.tails, chanFractalTailVersion{n, tail})
	})
	idx.pivots = chanFractalsFromMerged(idx.merged)
	return idx
}

// prefix returns exactly Fractals(bars[:k+1]) for a valid raw index k.
// Only the pivot whose right neighbor is the historical tail can differ
// from the corresponding finalized pivot sequence.
func (idx *chanFractalPrefixIndex) prefix(k int) []Pivot {
	j := sort.Search(len(idx.tails), func(i int) bool {
		return idx.tails[i].tail.end > k
	})
	if j == 0 {
		return nil
	}
	v := idx.tails[j-1]
	n := v.count
	if n < 3 {
		return nil
	}
	stable := sort.Search(len(idx.pivots), func(i int) bool {
		return idx.pivots[i].Merged >= n-2
	})
	p, ok := chanMergedPivot(
		idx.merged[n-3], idx.merged[n-2], v.tail, n-2,
	)
	total := stable
	if ok {
		total++
	}
	if total == 0 {
		return nil
	}
	// Independent ownership: no mutable slice aliases across snapshots.
	out := make([]Pivot, total)
	copy(out, idx.pivots[:stable])
	if ok {
		out[stable] = p
	}
	return out
}
func Pens(fs []Pivot, old bool) []Leg {
	// Preallocate, but keep nil for the empty case: an empty result must stay
	// nil so serialized output and identifier hashing do not shift null -> [].
	pivots := make([]Pivot, 0, len(fs))
	for _, f := range fs {
		n := len(pivots)
		if n == 0 {
			pivots = append(pivots, f)
			continue
		}
		last := pivots[n-1]
		if last.Top == f.Top {
			if f.Top && f.Price >= last.Price || !f.Top && f.Price <= last.Price {
				pivots[n-1] = f
			}
			continue
		}
		if f.Merged-last.Merged < 3 || f.Index-last.Index < 4 || old && f.Merged-last.Merged < 4 {
			continue
		}
		if f.Top && f.Price > last.Price || !f.Top && f.Price < last.Price {
			pivots = append(pivots, f)
		}
	}
	pens := make([]Leg, 0, len(pivots))
	for i := 1; i < len(pivots); i++ {
		a, b := pivots[i-1], pivots[i]
		r := Range{a.Point, b.Point}
		if !b.Top {
			r = Range{b.Point, a.Point}
		}
		known := b.Known
		confirmed := i+1 < len(pivots)
		if confirmed {
			known = pivots[i+1].Known
		}
		pens = append(pens, Leg{a.Point, b.Point, r, known, confirmed})
	}
	if len(pens) == 0 {
		return nil
	}
	return pens
}

func chanFeatures(fs []Range, next Range, up bool) []Range {
	n := len(fs)
	if n == 0 || !fs[n-1].contains(next) {
		return append(fs, next)
	}
	if n > 1 {
		up = fs[n-1].High.Price > fs[n-2].High.Price
	}
	fs[n-1] = fs[n-1].merge(next, up)
	return fs
}
func chanTriple(lines []Leg) (float64, float64) {
	a, b, c := lines[0].Span, lines[1].Span, lines[2].Span
	return max(a.Low.Price, b.Low.Price, c.Low.Price), min(a.High.Price, b.High.Price, c.High.Price)
}
func chanExtent(lines []Leg) Range {
	r := lines[0].Span
	for _, l := range lines[1:] {
		if l.Span.Low.Price < r.Low.Price {
			r.Low = l.Span.Low
		}
		if l.Span.High.Price > r.High.Price {
			r.High = l.Span.High
		}
	}
	return r
}
func chanReverse(lines []Leg, end int, up bool) int {
	var fs []Range
	for j := end + 1; j < len(lines); j += 2 {
		fs = chanFeatures(fs, lines[j].Span, up)
		n := len(fs)
		if n >= 3 && chanTurn(fs[n-3], fs[n-2], fs[n-1], up) {
			return j
		}
	}
	return -1
}

// Search both feature-sequence cases and the strong three-pen reversal.
// Choose the earliest knowable valid turn, with the earlier endpoint on ties.
func chanSegmentEnd(lines []Leg, start int, first bool, positions map[int]int) (end, known int) {
	end, known = -1, len(lines)
	anchor := lines[start].From.Price
	up := lines[start].To.Price > anchor
	accept := func(e, k int) {
		if k > known || k == known && e >= end {
			return
		}
		p := lines[e].From.Price
		r := chanExtent(lines[start:e])
		if up && (p <= anchor || r.High.Price > p || first && r.Low.Price < anchor) || !up && (p >= anchor || r.Low.Price < p || first && r.High.Price > anchor) {
			return
		}
		end, known = e, k
	}
	var fs []Range
	for j := start + 1; j < len(lines) && j <= known; j += 2 {
		fs = chanFeatures(fs, lines[j].Span, up)
		n := len(fs)
		if n < 3 || !chanTurn(fs[n-3], fs[n-2], fs[n-1], up) {
			continue
		}
		mid := fs[n-2]
		pivot := mid.Low
		if up {
			pivot = mid.High
		}
		e, ok := positions[pivot.Index]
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
			if up && r.High.Price <= pivot.Price || !up && r.Low.Price >= pivot.Price {
				accept(e, k)
			}
		}
	}
	for e := start + 3; e+2 < len(lines) && e+2 <= known; e += 2 {
		a, c, prior := lines[e], lines[e+2], lines[e-2].Span
		strong := up && a.To.Price < prior.Low.Price && c.To.Price < a.To.Price || !up && a.To.Price > prior.High.Price && c.To.Price > a.To.Price
		if strong {
			lo, hi := chanTriple(lines[e:])
			if lo <= hi {
				accept(e, e+2)
			}
		}
	}
	return
}
func chanDeveloping(lines []Leg, start int) Leg {
	best := start
	up := lines[start].To.Price > lines[start].From.Price
	for j := start + 2; j < len(lines); j += 2 {
		if up && lines[j].To.Price > lines[best].To.Price || !up && lines[j].To.Price < lines[best].To.Price {
			best = j
		}
	}
	return Leg{lines[start].From, lines[best].To, chanExtent(lines[start : best+1]), lines[len(lines)-1].Known, false}
}

// confirmedLegRuns visits contiguous, alternating runs without allocating or
// silently splicing across a provisional, malformed or disconnected member.
// Raw bar indices are the engine's time identity.
func confirmedLegRuns(lines []Leg, visit func([]Leg)) {
	start := -1
	for i, l := range lines {
		if !validConfirmedLeg(l) {
			if start >= 0 {
				visit(lines[start:i])
			}
			start = -1
			continue
		}
		if start >= 0 && !connectedLegs(lines[i-1], l) {
			visit(lines[start:i])
			start = -1
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		visit(lines[start:])
	}
}

func validConfirmedLeg(l Leg) bool {
	if !l.Confirmed || l.From.Index < 0 || l.From.Index >= l.To.Index || l.Known < l.To.Index ||
		l.From.Price == l.To.Price {
		return false
	}
	for _, p := range [...]Point{l.From, l.To, l.Span.Low, l.Span.High} {
		if p.Index < l.From.Index || p.Index > l.To.Index || !Positive(p.Price) {
			return false
		}
	}
	return l.Span.Low.Price <= min(l.From.Price, l.To.Price) &&
		l.Span.High.Price >= max(l.From.Price, l.To.Price)
}

func connectedLegs(a, b Leg) bool {
	return a.To == b.From && (a.To.Price > a.From.Price) != (b.To.Price > b.From.Price) && a.Known <= b.Known
}

func Segments(lines []Leg) []Leg {
	var out []Leg
	first := true
	confirmedLegRuns(lines, func(run []Leg) {
		if first {
			out = segmentsRun(run)
			first = false
		}
	})
	return out
}

func segmentsRun(lines []Leg) []Leg {
	positions := make(map[int]int, len(lines))
	for j, l := range lines {
		positions[l.From.Index] = j
	}
	start, bestKnown := -1, len(lines)
	var provisional []Leg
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
			if leg.To.Price > leg.From.Price && leg.Span.Low.Price >= leg.From.Price || leg.To.Price < leg.From.Price && leg.Span.High.Price <= leg.From.Price {
				provisional = []Leg{leg}
			}
		}
	}
	if start < 0 {
		return provisional
	}
	var out []Leg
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
		at := lines[known].Known
		if len(out) > 0 {
			at = max(at, out[len(out)-1].Known)
		}
		out = append(out, Leg{lines[start].From, lines[end].From, chanExtent(lines[start:end]), at, true})
		start = end
	}
	return out
}

func Zones(lines []Leg) []Zone {
	var out []Zone
	confirmedLegRuns(lines, func(run []Leg) { out = append(out, zonesRun(run)...) })
	return out
}

func zonesRun(lines []Leg) []Zone {
	var zones []Zone
	for i := 0; i+2 < len(lines); {
		lo, hi := chanTriple(lines[i:])
		if lo >= hi {
			i++
			continue
		}
		j := i + 3
		for j < len(lines) && lines[j].Span.High.Price >= lo && lines[j].Span.Low.Price <= hi {
			j++
		}
		zone := Zone{First: lines[i].From.Index, Last: lines[j-1].To.Index, Low: lo, High: hi, Broken: j < len(lines)}
		if zone.Broken {
			retest := lines[j]
			if retest.Span.Low.Price > hi && retest.To.Price < retest.From.Price || retest.Span.High.Price < lo && retest.To.Price > retest.From.Price {
				zone.Candidate = new(retest.To)
			}
		}
		zones = append(zones, zone)
		i = j
	}
	return zones
}
func Analyze(bars []market.Bar, old bool) Chart {
	fs := Fractals(bars)
	pens := Pens(fs, old)
	segments := Segments(pens)
	return Chart{fs, pens, segments, Zones(pens), Zones(segments)}
}
