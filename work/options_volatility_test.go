package main

import (
	"math"
	"testing"
	"time"

	"candle/market"
)

func TestVolatilityReport(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	near, far := now.Add(30*24*time.Hour), now.Add(90*24*time.Hour)
	quote := func(exp time.Time, k, iv float64, call bool) market.Option {
		return market.Option{Expiry: exp, Strike: 100 * math.Exp(k), Underlying: 100, Index: 99, IV: iv, Call: call}
	}
	opts := []market.Option{
		quote(far, 0, .6, true),
		quote(near, .1, .4, true), quote(near, -.1, .5, false),
		quote(near, 0, .45, true), quote(near, 0, .47, false),
		quote(near, .1, .99, false), // ITM ignored
		quote(now, 0, .8, true), quote(near, 0, math.NaN(), true),
		quote(near, -.4, .55, false), quote(near, .4, .39, true),
	}
	got := buildVolatility(opts, now)
	if len(got.expiries) != 2 {
		t.Fatalf("expiries: %+v", got)
	}
	e := got.expiries[0]
	if e.expiry != near || e.days != 30 || e.forward != 100 || len(e.points) != 5 {
		t.Fatalf("near: %+v", e)
	}
	if !e.hasATM || math.Abs(e.atm-.46) > 1e-12 {
		t.Errorf("ATM = %v, %v", e.atm, e.hasATM)
	}
	if !e.hasRR || e.rr25 >= 0 {
		t.Errorf("RR25 = %v, %v", e.rr25, e.hasRR)
	}
	if e := got.expiries[1]; e.expiry != far || e.atm != .6 || !e.hasATM || e.hasRR {
		t.Errorf("far: %+v", e)
	}
	if len(buildVolatility(nil, now).expiries) != 0 {
		t.Fatal("empty chain")
	}
}

func TestVolatilityInterpolation(t *testing.T) {
	points := []volPoint{{-.1, .5}, {.1, .3}}
	if iv, ok := volInterpolate(points, 0); !ok || math.Abs(iv-.4) > 1e-12 {
		t.Fatalf("ATM %v, %v", iv, ok)
	}
	if _, ok := volInterpolate(points, -.2); ok {
		t.Fatal("extrapolated")
	}
	if _, ok := volInterpolate(points[:1], 0); ok {
		t.Fatal("single off-ATM quote")
	}
	// A flat smile has exactly zero risk reversal when both delta wings
	// are bracketed.
	e := volExpiry{days: 30, points: []volPoint{{-.4, .4}, {0, .4}, {.4, .4}}}
	c, cok := volWing25(e, true)
	p, pok := volWing25(e, false)
	if !cok || !pok || c != p || c != .4 {
		t.Fatalf("flat smile: %v %v / %v %v", c, cok, p, pok)
	}
	e.points = []volPoint{{.4, .4}}
	if _, ok := volWing25(e, true); ok {
		t.Fatal("extrapolated delta")
	}
}
