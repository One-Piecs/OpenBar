package main

import (
	"cmp"
	"math"
	"slices"
	"time"

	"candle/market"
)

// The expiry groups of the GEX table, by the time left until an option
// expires: under a day, under two, then up to a week, a month, a quarter and
// beyond.
const (
	gex0DTE = iota
	gex1DTE
	gexWeek
	gexMonth
	gexQuarter
	gexLater
	gexBuckets
)

// gexNear is how far from the price a strike counts: the table lists those
// within it, and the key levels are picked from them.
const (
	gexNear  = 0.15
	gexReach = 0.30
	gexSteps = 240
)

var gexBucketNames = [gexBuckets]string{"0DTE", "1DTE", "2-7DTE", "8-30", "31-90", "90+"}

func gexBucketOf(left time.Duration) int {
	const day = 24 * time.Hour
	switch {
	case left < day:
		return gex0DTE
	case left < 2*day:
		return gex1DTE
	case left <= 7*day:
		return gexWeek
	case left <= 30*day:
		return gexMonth
	case left <= 90*day:
		return gexQuarter
	}
	return gexLater
}

// gexStrike is one strike's modeled gamma exposure, in dollars per 1% move:
// the calls' (positive), the puts' (negative), the net in each expiry group
// and in all.
type gexStrike struct {
	strike    float64
	call, put float64
	by        [gexBuckets]float64
	net       float64
}

type gexLevelKind int

const (
	gexCallRes gexLevelKind = iota
	gexPutSup
	gexMagnet
	gexRank // GEX 1..4, rank says which
)

type gexLevel struct {
	kind  gexLevelKind
	rank  int
	price float64
	gex   float64
}

// gexExposure is signed (calls minus puts) and gross (calls plus puts)
// exposure, at the same hypothetical underlying price, in USD per 1% move.
type gexExposure struct {
	net, gross float64
}

type gexPoint struct {
	price float64
	gexExposure
}

type gexCrossing struct {
	price  float64
	rising bool // negative to positive as scenario price increases
}

type gexScenario struct {
	count        int
	floored      int // live options with less than an hour to expiry
	profile      []gexPoint
	crossings    []gexCrossing
	ivDown, ivUp float64 // net at reference price with relative IV shocks of ±10%
}

type gexReport struct {
	currency  string
	spot      float64
	strikes   []gexStrike
	levels    []gexLevel
	atPrice   float64
	flip      float64 // legacy nearest negative-to-positive crossing
	at        time.Time
	scenarios [gexBuckets + 1]gexScenario // all, then each maturity bucket
	settled   int
}

// bsGamma is Black–Scholes gamma with no interest: φ(d1) / (S σ √T).
func bsGamma(s, k, sigma, t float64) float64 {
	if s <= 0 || k <= 0 || sigma <= 0 || t <= 0 {
		return 0
	}
	v := sigma * math.Sqrt(t)
	d1 := (math.Log(s/k) + v*v/2) / v
	return math.Exp(-d1*d1/2) / math.Sqrt(2*math.Pi) / (s * v)
}

// yearsLeft is the time until expiry in years, at least an hour.
func yearsLeft(expiry, now time.Time) float64 {
	return max(expiry.Sub(now), time.Hour).Hours() / (365 * 24)
}

// optionGEX is a signed gamma exposure proxy, not observed dealer positioning.
// OI already includes the contract multiplier; call-positive/put-negative
// assumes dealers are long all calls and short all puts.
func optionGEX(o market.Option, s float64, now time.Time) float64 {
	if !o.Expiry.After(now) {
		return 0
	}
	g := bsGamma(s, o.Strike, o.IV, yearsLeft(o.Expiry, now)) * o.OI * s * s * 0.01
	if o.Call {
		return g
	}
	return -g
}

// totalGEXAt is every option's GEX were the price at s.
func totalGEXAt(opts []market.Option, s float64, now time.Time) float64 {
	sum := 0.0
	for _, o := range opts {
		sum += optionGEX(o, s, now)
	}
	return sum
}

// gexSpot is the coin's index price as Deribit reports it, else the nearest
// expiry's underlying.
func gexSpot(opts []market.Option) float64 {
	var near market.Option
	for _, o := range opts {
		if o.Index > 0 {
			return o.Index
		}
		if near.Underlying == 0 || o.Expiry.Before(near.Expiry) {
			near = o
		}
	}
	return near.Underlying
}

// buildGEX sums opts by strike and expiry group, each at its own
// underlying's price, and picks the levels.
func buildGEX(currency string, opts []market.Option, now time.Time) gexReport {
	// A provider snapshot can straddle settlement. Do not use those rows
	// for the index price, strikes or scenario profile.
	n := len(opts)
	opts = slices.DeleteFunc(slices.Clone(opts), func(o market.Option) bool { return !o.Expiry.After(now) })
	r := gexReport{currency: currency, spot: gexSpot(opts), at: now, settled: n - len(opts)}
	var groups [gexBuckets][]market.Option
	byStrike := make(map[float64]int)
	for _, o := range opts {
		groups[gexBucketOf(o.Expiry.Sub(now))] = append(groups[gexBucketOf(o.Expiry.Sub(now))], o)
		i, ok := byStrike[o.Strike]
		if !ok {
			i = len(r.strikes)
			byStrike[o.Strike] = i
			r.strikes = append(r.strikes, gexStrike{strike: o.Strike})
		}
		st := &r.strikes[i]
		g := optionGEX(o, o.Underlying, now)
		if o.Call {
			st.call += g
		} else {
			st.put += g
		}
		st.by[gexBucketOf(o.Expiry.Sub(now))] += g
		st.net += g
	}
	slices.SortFunc(r.strikes, func(a, b gexStrike) int { return cmp.Compare(a.strike, b.strike) })
	r.levels = gexLevels(r.strikes, r.spot)
	if r.spot > 0 {
		r.scenarios[0] = buildGEXScenario(opts, r.spot, now)
		r.atPrice = r.scenarios[0].profile[gexSteps/2].net
		for _, c := range r.scenarios[0].crossings {
			if c.rising && (r.flip == 0 || math.Abs(c.price-r.spot) < math.Abs(r.flip-r.spot)) {
				r.flip = c.price
			}
		}
		for i, group := range groups {
			r.scenarios[i+1] = buildGEXScenario(group, r.spot, now)
		}
	}
	return r
}

// gexLevels picks the call resistance (the largest call GEX above spot), the
// put support (the largest put GEX below), the magnet (the largest positive
// net) and GEX 1..4 (the largest net either way, not already picked).
func gexLevels(strikes []gexStrike, spot float64) []gexLevel {
	// A level far from the price says nothing of where it goes next: today's
	// largest positive strike may be 40% away.
	strikes = slices.DeleteFunc(slices.Clone(strikes), func(st gexStrike) bool { return math.Abs(st.strike/spot-1) > gexNear })
	var out []gexLevel
	taken := map[float64]bool{}
	pick := func(kind gexLevelKind, score func(gexStrike) float64, val func(gexStrike) float64) {
		best, bestScore := -1, 0.0
		for i, st := range strikes {
			if sc := score(st); sc > bestScore {
				best, bestScore = i, sc
			}
		}
		if best >= 0 {
			st := strikes[best]
			out = append(out, gexLevel{kind: kind, price: st.strike, gex: val(st)})
			taken[st.strike] = true
		}
	}
	net := func(st gexStrike) float64 { return st.net }
	pick(gexCallRes, func(st gexStrike) float64 {
		if st.strike <= spot {
			return 0
		}
		return st.call
	}, func(st gexStrike) float64 { return st.call })
	pick(gexPutSup, func(st gexStrike) float64 {
		if st.strike >= spot {
			return 0
		}
		return -st.put
	}, func(st gexStrike) float64 { return st.put })
	pick(gexMagnet, net, net)
	rest := slices.DeleteFunc(strikes, func(st gexStrike) bool { return taken[st.strike] || st.net == 0 })
	slices.SortStableFunc(rest, func(a, b gexStrike) int { return cmp.Compare(math.Abs(b.net), math.Abs(a.net)) })
	for i, st := range rest[:min(len(rest), 4)] {
		out = append(out, gexLevel{kind: gexRank, rank: i + 1, price: st.strike, gex: st.net})
	}
	return out
}

// exposureAt holds OI and mark IV fixed across spot scenarios; ivScale is
// a relative shock to every mark IV, not a fitted surface or sticky-delta model.
func exposureAt(opts []market.Option, spot float64, now time.Time, ivScale float64) gexExposure {
	var e gexExposure
	for _, o := range opts {
		o.IV *= ivScale
		g := optionGEX(o, spot, now)
		e.net += g
		e.gross += math.Abs(g)
	}
	return e
}

func buildGEXScenario(opts []market.Option, spot float64, now time.Time) gexScenario {
	s := gexScenario{count: len(opts)}
	if len(opts) == 0 {
		// The all-chain caller always has live options. Empty buckets are marked
		// explicitly rather than drawing an apparently measured zero profile.
		return s
	}
	for _, o := range opts {
		if o.Expiry.Sub(now) < time.Hour {
			s.floored++
		}
	}
	s.profile = make([]gexPoint, gexSteps+1)
	for i := range s.profile {
		price := spot * (1 + gexReach*float64(2*i-gexSteps)/gexSteps)
		s.profile[i] = gexPoint{price, exposureAt(opts, price, now, 1)}
	}
	s.ivDown = exposureAt(opts, spot, now, .9).net
	s.ivUp = exposureAt(opts, spot, now, 1.1).net
	s.crossings = gexCrossings(s.profile, func(p float64) float64 {
		return totalGEXAt(opts, p, now)
	})
	return s
}

// gexCrossings finds every sign reversal bracketed by the sampled points
// (in either direction). Skip exact zeros until the next nonzero sign so
// zero tails and tangencies are not reported as flips. Refine brackets by
// bisection; roots narrower than the sampling interval may be missed.
func gexCrossings(profile []gexPoint, netAt func(float64) float64) []gexCrossing {
	var out []gexCrossing
	var prev gexPoint
	for _, pt := range profile {
		if pt.net == 0 {
			continue
		}
		if prev.net != 0 && (prev.net < 0) != (pt.net < 0) {
			lo, hi := prev.price, pt.price
			for i := 0; i < 32; i++ {
				mid := lo + (hi-lo)/2
				g := netAt(mid)
				if g == 0 {
					lo, hi = mid, mid
					break
				}
				if (g < 0) == (prev.net < 0) {
					lo = mid
				} else {
					hi = mid
				}
			}
			out = append(out, gexCrossing{lo + (hi-lo)/2, prev.net < 0})
		}
		prev = pt
	}
	return out
}
