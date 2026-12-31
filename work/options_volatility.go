package main

import (
	"math"
	"slices"
	"time"

	"candle/market"
)

// volPoint is a marked OTM quote at log(K/F), with IV in fractional units.
type volPoint struct {
	k, iv float64
}

type volExpiry struct {
	expiry        time.Time
	days, forward float64
	points        []volPoint
	atm, rr25     float64
	hasATM, hasRR bool
}

type volReport struct {
	expiries []volExpiry
}

func volPositive(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// buildVolatility groups live quotes by settlement time. A median of the
// expiry-specific references is used as F, not the spot index.
func buildVolatility(opts []market.Option, now time.Time) volReport {
	groups := make(map[time.Time][]market.Option)
	for _, o := range opts {
		if !o.Expiry.After(now) || !volPositive(o.Strike) || !volPositive(o.IV) || !volPositive(o.Underlying) {
			continue
		}
		expiry := o.Expiry.UTC()
		groups[expiry] = append(groups[expiry], o)
	}
	var report volReport
	for expiry, quotes := range groups {
		forwards := make([]float64, len(quotes))
		for i, o := range quotes {
			forwards[i] = o.Underlying
		}
		slices.Sort(forwards)
		f := forwards[len(forwards)/2]
		if n := len(forwards); n%2 == 0 {
			f = forwards[n/2-1]/2 + f/2
		}
		e := volExpiry{expiry: expiry, forward: f, days: expiry.Sub(now).Hours() / 24}
		// Keep puts below F, calls above F, and both at F. Duplicate marks
		// at one strike are averaged, without weighting by open interest.
		type mean struct {
			iv float64
			n  int
		}
		marks := make(map[float64]mean)
		for _, o := range quotes {
			if (o.Strike < f && o.Call) || (o.Strike > f && !o.Call) {
				continue
			}
			m := marks[o.Strike]
			m.n++
			m.iv += (o.IV - m.iv) / float64(m.n)
			marks[o.Strike] = m
		}
		for strike, m := range marks {
			e.points = append(e.points, volPoint{math.Log(strike) - math.Log(f), m.iv})
		}
		slices.SortFunc(e.points, func(a, b volPoint) int {
			if a.k < b.k {
				return -1
			}
			if a.k > b.k {
				return 1
			}
			return 0
		})
		if len(e.points) == 0 {
			continue
		}
		e.atm, e.hasATM = volInterpolate(e.points, 0)
		call, cOK := volWing25(e, true)
		put, pOK := volWing25(e, false)
		e.rr25, e.hasRR = call-put, cOK && pOK
		report.expiries = append(report.expiries, e)
	}
	slices.SortFunc(report.expiries, func(a, b volExpiry) int { return a.expiry.Compare(b.expiry) })
	return report
}

// volInterpolate never extrapolates. An exact observed point is sufficient.
func volInterpolate(points []volPoint, k float64) (float64, bool) {
	for i, p := range points {
		if p.k == k {
			return p.iv, true
		}
		if i > 0 && points[i-1].k < k && k < p.k {
			q := points[i-1]
			return q.iv + (p.iv-q.iv)*(k-q.k)/(p.k-q.k), true
		}
	}
	return 0, false
}

// volWing25 uses undiscounted Black forward delta, and finds the first
// 25-delta crossing outwards from ATM on the observed OTM wing. Interpolate
// the two adjacent marked IVs in delta space; never extrapolate.
func volWing25(e volExpiry, call bool) (float64, bool) {
	var previousDelta, previousIV float64
	havePrevious := false
	for i := range e.points {
		j := i
		if !call {
			j = len(e.points) - 1 - i
		}
		p := e.points[j]
		if (call && p.k < 0) || (!call && p.k > 0) {
			continue
		}
		v := p.iv * math.Sqrt(e.days/365)
		if !volPositive(v) {
			continue
		}
		d1 := -p.k/v + v/2
		delta := 0.5 * math.Erfc(-d1/math.Sqrt2)
		if !call {
			delta = 0.5 * math.Erfc(d1/math.Sqrt2)
		}
		if delta == 0.25 {
			return p.iv, true
		}
		if havePrevious && (previousDelta-0.25)*(delta-0.25) < 0 {
			return previousIV + (p.iv-previousIV)*(0.25-previousDelta)/(delta-previousDelta), true
		}
		previousDelta, previousIV, havePrevious = delta, p.iv, true
	}
	return 0, false
}
