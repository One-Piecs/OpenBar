package main

import (
	"candle/chanlun"
	"candle/market"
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

// The following adapters preserve existing application-private types during
// engine migration. No structure algorithm is implemented in the UI package.
func chanMapSlice[A, B any](src []A, convert func(A) B) []B {
	if src == nil {
		return nil
	}
	out := make([]B, len(src))
	for i, v := range src {
		out[i] = convert(v)
	}
	return out
}

func enginePoint(p chanPoint) chanlun.Point { return chanlun.Point{Index: p.i, Price: p.price} }
func chartPoint(p chanlun.Point) chanPoint { return chanPoint{p.Index, p.Price} }
func engineRange(r chanRange) chanlun.Range { return chanlun.Range{Low: enginePoint(r.low), High: enginePoint(r.high)} }
func chartRange(r chanlun.Range) chanRange { return chanRange{chartPoint(r.Low), chartPoint(r.High)} }
func enginePivot(p chanPivot) chanlun.Pivot {
	return chanlun.Pivot{Point: enginePoint(p.chanPoint), Top: p.top, Merged: p.merged, Known: p.known}
}
func chartPivot(p chanlun.Pivot) chanPivot {
	return chanPivot{chartPoint(p.Point), p.Top, p.Merged, p.Known}
}
func engineLeg(l chanLeg) chanlun.Leg {
	return chanlun.Leg{From: enginePoint(l.from), To: enginePoint(l.to), Span: engineRange(l.span), Known: l.known, Confirmed: l.confirmed}
}
func chartLeg(l chanlun.Leg) chanLeg {
	return chanLeg{chartPoint(l.From), chartPoint(l.To), chartRange(l.Span), l.Known, l.Confirmed}
}
func engineZone(z chanZone) chanlun.Zone {
	out := chanlun.Zone{Broken: z.broken, First: z.first, Last: z.last, Low: z.low, High: z.high}
	if z.candidate != nil {
		p := enginePoint(*z.candidate)
		out.Candidate = &p
	}
	return out
}
func chartZone(z chanlun.Zone) chanZone {
	out := chanZone{broken: z.Broken, first: z.First, last: z.Last, low: z.Low, high: z.High}
	if z.Candidate != nil {
		p := chartPoint(*z.Candidate)
		out.candidate = &p
	}
	return out
}
func engineChart(c chanChart) chanlun.Chart {
	return chanlun.Chart{
		Pivots: chanMapSlice(c.pivots, enginePivot),
		Pens: chanMapSlice(c.pens, engineLeg),
		Segments: chanMapSlice(c.segments, engineLeg),
		PenZones: chanMapSlice(c.penZones, engineZone),
		SegmentZones: chanMapSlice(c.segmentZones, engineZone),
	}
}
func chartChan(c chanlun.Chart) chanChart {
	return chanChart{
		pivots: chanMapSlice(c.Pivots, chartPivot),
		pens: chanMapSlice(c.Pens, chartLeg),
		segments: chanMapSlice(c.Segments, chartLeg),
		penZones: chanMapSlice(c.PenZones, chartZone),
		segmentZones: chanMapSlice(c.SegmentZones, chartZone),
	}
}

func chanFractals(bars []market.Bar) []chanPivot {
	return chanMapSlice(chanlun.Fractals(bars), chartPivot)
}
func chanPens(fs []chanPivot, old bool) []chanLeg {
	return chanMapSlice(chanlun.Pens(chanMapSlice(fs, enginePivot), old), chartLeg)
}
func chanSegments(lines []chanLeg) []chanLeg {
	return chanMapSlice(chanlun.Segments(chanMapSlice(lines, engineLeg)), chartLeg)
}
func chanZones(lines []chanLeg) []chanZone {
	return chanMapSlice(chanlun.Zones(chanMapSlice(lines, engineLeg)), chartZone)
}
func analyzeChan(bars []market.Bar, old bool) chanChart {
	return chartChan(chanlun.Analyze(bars, old))
}
