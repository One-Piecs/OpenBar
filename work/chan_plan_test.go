package main

import (
	"testing"

	"candle/market"
)

func TestChanPlanLifecycle(t *testing.T) {
	p := chanPlan{long: true, trigger: 100, entryLow: 100, entryHigh: 101, stop: 95, target1: 109, target2: 115, through: 1, previousClose: 99, status: "waiting"}
	p.advance(market.Bar{T: 1, C: 100, H: 101, L: 99})
	if p.status != "waiting" {
		t.Fatal("creation bar changed plan")
	}
	p.advance(market.Bar{T: 2, C: 100.5, H: 101, L: 99})
	if p.status != "triggered" {
		t.Fatalf("expected trigger: %+v", p)
	}
	p.advance(market.Bar{T: 3, C: 104, H: 116, L: 94})
	if p.status != "invalidated" {
		t.Fatalf("ambiguous stop and target: %+v", p)
	}
	p.advance(market.Bar{T: 4, C: 110, H: 120, L: 110})
	if p.status != "invalidated" {
		t.Fatal("terminal status changed")
	}
}
func TestChanPlanExpiryAndTargets(t *testing.T) {
	p := chanPlan{long: false, trigger: 100, entryLow: 99, entryHigh: 100, stop: 105, target1: 91, target2: 85, through: 1, previousClose: 101, status: "waiting"}
	p.advance(market.Bar{T: 2, C: 99.5, H: 101, L: 99})
	if p.status != "triggered" {
		t.Fatalf("short trigger %+v", p)
	}
	p.advance(market.Bar{T: 3, C: 90, H: 99, L: 84})
	if p.status != "target" {
		t.Fatalf("target %+v", p)
	}
	q := chanPlan{long: true, trigger: 100, entryLow: 100, entryHigh: 101, stop: 90, target1: 120, target2: 130, through: 1, previousClose: 95, status: "waiting"}
	for i := 2; i <= 13; i++ {
		q.advance(market.Bar{T: int64(i), C: 95, H: 96, L: 94})
	}
	if q.status != "invalidated" || q.evaluated != 12 {
		t.Fatalf("expiry %+v", q)
	}
}

func TestChanPlansRebuild(t *testing.T) {
	bars := fakeBars(300, 60000)
	plans := rebuildChanPlans(bars, false)
	for _, p := range plans {
		if p.status == "" || p.generated > bars[len(bars)-1].T || p.stop <= 0 || p.target1 <= 0 || p.target2 <= 0 {
			t.Fatalf("plan %+v", p)
		}
	}
	if plans[0].entryLow <= plans[0].stop || plans[1].entryHigh >= plans[1].stop {
		t.Fatalf("invalid levels %+v", plans)
	}
}

func TestChanPlansResumeRollingWindow(t *testing.T) {
	bars := fakeBars(80, 60000)
	original := rebuildChanPlans(bars[:60], false)
	next, ok := resumeChanPlans(bars[10:70], false, original, bars[59], bars[:60])
	if !ok {
		t.Fatal("overlapping history should resume")
	}
	for _, p := range next {
		if p.through != bars[69].T {
			t.Fatalf("last evaluated time %+v", p)
		}
	}
	changed := append([]market.Bar(nil), bars[10:70]...)
	changed[25].C += 1
	if _, ok := resumeChanPlans(changed, false, original, bars[59], bars[:60]); ok {
		t.Fatal("accepted corrected overlap")
	}
	if _, ok := resumeChanPlans(bars[61:70], false, original, bars[59], bars[:60]); ok {
		t.Fatal("accepted missing checkpoint")
	}
}

func TestChanPlanControlsVisible(t *testing.T) {
	a := withIndicators("chan")
	a.bars = fakeBars(100, 60000)
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	s.planReady = true
	s.plans[0] = chanPlan{long: true, entryLow: 100, entryHigh: 101, trigger: 100, stop: 95, target1: 110, target2: 115, status: "waiting"}
	tt := newTester(a, true)
	tt.Frame()
	if _, ok := tt.Find("预判"); !ok {
		t.Fatal("forecast mode control missing")
	}
	if _, ok := tt.Find("计划"); !ok {
		t.Fatal("plan mode control missing")
	}
	a.chanShowPlan = true
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("做多"); !ok {
		t.Fatal("long control missing")
	}
	if _, ok := tt.Find("做空"); !ok {
		t.Fatal("short control missing")
	}
}
