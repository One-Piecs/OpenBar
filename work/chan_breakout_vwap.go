package main

import (
	"math"
	"time"

	"candle/market"
	"candle/wave"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type chanBreakoutVWAP struct {
	Status string
	Anchor int
	Up     bool
	Points []avwapPoint
}

func chanShowBreakoutVWAP(params []float64) bool { return len(params) > 9 && params[9] != 0 }

// Detect crossings only against a center that existed before the candle.
func chanBreakoutAt(bars []market.Bar, i int, old bool) (up, found bool) {
	if i < 2 || i >= len(bars) || bars[i-1].C == bars[i].C {
		return false, false
	}
	ch := analyzeChan(bars[:i], old)
	for _, zs := range [][]chanZone{ch.SegmentZones, ch.PenZones} {
		if len(zs) == 0 {
			continue
		}
		z := zs[len(zs)-1]
		if z.Broken || bars[i-1].C < z.Low || bars[i-1].C > z.High {
			continue
		}
		if bars[i].C > z.High {
			return true, true
		}
		if bars[i].C < z.Low {
			return false, true
		}
	}
	return false, false
}

// AVWAP's manual TWAP fallback is deliberately not used for missing volume.
func chanWeightedBreakout(bars []market.Bar, anchor int, up bool) chanBreakoutVWAP {
	r := chanBreakoutVWAP{Status: "no-volume", Anchor: anchor, Up: up}
	if anchor < 0 || anchor >= len(bars) {
		r.Status = "no-anchor"
		return r
	}
	var total, mean float64
	for i := anchor; i < len(bars); i++ {
		b := bars[i]
		if !chanBarValidOHLCV(b) {
			r.Status = "incomplete"
			r.Points = nil
			return r
		}
		if b.V == 0 && b.H != b.L {
			r.Points = nil
			return r
		}
		if b.V > 0 {
			total += b.V
			mean += ((b.H+b.L+b.C)/3 - mean) * (b.V / total)
			if math.IsInf(total, 0) || !chanPositive(mean) {
				r.Status = "incomplete"
				r.Points = nil
				return r
			}
		}
		if total > 0 {
			r.Points = append(r.Points, avwapPoint{Idx: i, VWAP: mean})
		}
	}
	if len(r.Points) > 0 {
		r.Status = "ready"
	}
	return r
}

// Calendar-aware adjacency on verified Hub bars. Unknown schedules or
// ambiguous timestamps fail closed instead of silently bridging a gap.
func chanBreakoutAdjacent(symbol, session, source, interval string, a, b market.Bar) bool {
	if b.T <= a.T {
		return false
	}
	iv, ok := intervalOf(interval)
	if !ok {
		return false
	}
	if !market.IsListed(symbol) {
		return wave.CalendarForSymbol(symbol) == "24/7" && barClose(a.T, iv) == b.T
	}
	if source != "hub" {
		return false
	}
	ac, ok := chanListedClose(symbol, session, interval, a.T)
	if !ok {
		return false
	}
	bc, ok := chanListedClose(symbol, session, interval, b.T)
	if !ok || bc <= ac {
		return false
	}
	cal := wave.LookupCalendar(wave.CalendarForSymbol(symbol))
	start, end := time.UnixMilli(ac), time.UnixMilli(b.T)
	if interval == "1d" || interval == "1w" || interval == "1M" {
		left, right := start.In(cal.Loc), time.UnixMilli(bc).In(cal.Loc)
		day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 12, 0, 0, 0, cal.Loc) }
		first, last := day(left), day(right)
		bucket := func(d time.Time) time.Time {
			if interval == "1w" {
				return d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
			}
			if interval == "1M" {
				return d.AddDate(0, 0, 1-d.Day())
			}
			return d
		}
		if !bucket(last).After(bucket(first)) {
			return false
		}
		for d := first.AddDate(0, 0, 1); d.Before(bucket(last)); d = d.AddDate(0, 0, 1) {
			if !cal.InCoverage(d.Format("2006-01-02")) {
				return false
			}
			if _, open := cal.SessionWindowFor(d); open {
				return false
			}
		}
		return true
	}
	if end.Before(start) || end.Sub(start) > 14*24*time.Hour {
		return false
	}
	if end.Equal(start) {
		return true
	}
	overlap := func(lo, hi time.Time) bool { return lo.Before(end) && hi.After(start) }
	if cal.Name == "XNYS" && session == "eth" {
		for h := start.UTC().Truncate(time.Hour); h.Before(end); h = h.Add(time.Hour) {
			c, _, ok := wave.ResolveBarCloseTimeForSession(cal.Name, session, "1h", h)
			if ok && overlap(h, c) {
				return false
			}
		}
		return true
	}
	l := start.In(cal.Loc)
	for d := time.Date(l.Year(), l.Month(), l.Day(), 12, 0, 0, 0, cal.Loc); !d.After(end.In(cal.Loc).AddDate(0, 0, 1)); d = d.AddDate(0, 0, 1) {
		if !cal.InCoverage(d.Format("2006-01-02")) {
			return false
		}
		w, open := cal.SessionWindowFor(d)
		if !open {
			continue
		}
		if w.HasBreak {
			if overlap(w.Open, w.BreakStart) || overlap(w.BreakEnd, w.Close) {
				return false
			}
		} else if overlap(w.Open, w.Close) {
			return false
		}
	}
	return true
}

// Search the full loaded closed prefix on first use, then only appended
// bars on a verified unchanged prefix. Runs in the existing analysis worker.
func computeChanBreakoutVWAP(bars []market.Bar, symbol, session, source, interval string, old bool, previousCount int, previous chanBreakoutVWAP) chanBreakoutVWAP {
	for i := len(bars) - 1; i >= max(2, previousCount); i-- {
		if !chanBarValidOHLCV(bars[i-1]) || !chanBarValidOHLCV(bars[i]) || !chanBreakoutAdjacent(symbol, session, source, interval, bars[i-1], bars[i]) {
			return chanBreakoutVWAP{Status: "incomplete", Anchor: -1}
		}
		if up, found := chanBreakoutAt(bars, i, old); found {
			return chanWeightedBreakout(bars, i, up)
		}
	}
	if previousCount > 0 && (previous.Status == "ready" || previous.Status == "no-volume") {
		return chanWeightedBreakout(bars, previous.Anchor, previous.Up)
	}
	if previousCount > 0 && previous.Status == "incomplete" {
		return previous
	}
	return chanBreakoutVWAP{Status: "no-anchor", Anchor: -1}
}

func drawChanBreakoutVWAP(cv canvas, r chanBreakoutVWAP) {
	if r.Status != "ready" || len(r.Points) == 0 {
		return
	}
	col := s.Hex("#9969cd")
	p := r.Points
	for i := 1; i < len(p); i++ {
		if p[i].Idx < cv.from || p[i-1].Idx > cv.to {
			continue
		}
		strokeLine(cv.p, cv.x(p[i-1].Idx), cv.y(p[i-1].VWAP), cv.x(p[i].Idx), cv.y(p[i].VWAP), 1.5, col, lineSolid)
	}
	if p[0].Idx >= cv.from && p[0].Idx <= cv.to {
		var mark ui.Path
		cv.p.FillPath(mark.Circle(cv.x(p[0].Idx), cv.y(p[0].VWAP), 3), col)
	}
}
