package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWaveIndicatorsRegisteredAndSearchable(t *testing.T) {
	if k, ok := kindOf("wave"); !ok || k.category != "趋势" {
		t.Fatalf("wave indicator missing or wrong category: ok=%v k=%+v", ok, k)
	}
	if k, ok := kindOf("autofib"); !ok || k.category != "趋势" {
		t.Fatalf("autofib indicator missing or wrong category: ok=%v k=%+v", ok, k)
	}
	if hits := searchKinds("Elliott"); len(hits) == 0 || hits[0].key != "wave" {
		t.Fatalf("expected Elliott search to match wave, got %+v", hits)
	}
	if hits := searchKinds("Auto Fibonacci"); len(hits) == 0 || hits[0].key != "autofib" {
		t.Fatalf("expected Auto Fibonacci search to match autofib, got %+v", hits)
	}
	if wk, _ := kindOf("wave"); newApplication(defaultSettings(), "", testApp().bin, func(f func()) { f() }).canAlertIndicator(wk) {
		t.Fatal("structural wave overlay should not register generic bar alerts")
	}
}

func TestWaveAndAutoFibOffscreenThemesAndCoexistence(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := withIndicators("chan", "wave", "autofib")
		tt := newTester(a, dark)
		tt.Frame()
		tt.Frame()

		waveInd := a.findIndicatorByKind("wave")
		if waveInd == nil {
			t.Fatal("wave indicator not attached")
		}
		s := a.seriesFor(waveInd)
		res, ok := a.activeWaveResult(s)
		if !ok || len(res.Levels) == 0 {
			t.Fatalf("dark=%v expected active wave result", dark)
		}
		if !tt.HasText("EW") {
			t.Fatalf("dark=%v expected EW legend on chart", dark)
		}
	}
}

func TestWaveRawOHLCInvarianceAcrossHeikinAndRenko(t *testing.T) {
	a := withIndicators("wave")
	tt := newTester(a, false)
	tt.Frame()

	waveInd := a.findIndicatorByKind("wave")
	baseSeries := a.seriesFor(waveInd)
	baseRes, ok := a.activeWaveResult(baseSeries)
	if !ok {
		t.Fatal("expected base wave result")
	}
	baseChain := baseRes.Chain
	baseRev := baseRes.DataRevision

	for _, chartType := range []string{"heikin", "renko"} {
		a.set.Chart.Type = chartType
		tt.Frame()
		tt.Frame()
		gotRes, ok := a.activeWaveResult(a.seriesFor(waveInd))
		if !ok {
			t.Fatalf("chartType=%s missing wave result", chartType)
		}
		if gotRes.Chain != baseChain || gotRes.DataRevision != baseRev {
			t.Fatalf("chartType=%s mutated raw wave analysis: (%q,%q) vs (%q,%q)",
				chartType, gotRes.Chain, gotRes.DataRevision, baseChain, baseRev)
		}
	}
}

func TestWaveMultiChartIsolation(t *testing.T) {
	set := defaultSettings()
	set.Layout = "2h"
	set.Charts = []chartSettings{
		{Symbol: "BTCUSDT", Interval: "1h"},
		{Symbol: "ETHUSDT", Interval: "1h"},
	}
	a := testAppFrom(set)
	a.cells[0].bars = fakeBars(300, 3_600_000)
	a.cells[1].bars = fakeBars(300, 3_600_000)
	// Offset second cell prices cleanly to guarantee distinct wave pivots.
	for i := range a.cells[1].bars {
		a.cells[1].bars[i].O *= 0.05
		a.cells[1].bars[i].H *= 0.05
		a.cells[1].bars[i].L *= 0.05
		a.cells[1].bars[i].C *= 0.05
	}
	a.cells[0].loading, a.cells[1].loading = false, false

	a.on(a.cells[0], func() {
		k, _ := kindOf("wave")
		a.addIndicator(k)
	})
	a.on(a.cells[1], func() {
		k, _ := kindOf("wave")
		a.addIndicator(k)
		a.waveScenarioHidden[0] = true
	})

	tt := ui.NewTester(a.render, 1320, 820)
	tt.Frame()
	tt.Frame()

	if a.cells[0].waveScenarioHidden[0] {
		t.Fatal("cell 1 scenario visibility leaked into cell 0")
	}
	var s0, s1 *series
	a.on(a.cells[0], func() { s0 = a.seriesFor(a.findIndicatorByKind("wave")) })
	a.on(a.cells[1], func() { s1 = a.seriesFor(a.findIndicatorByKind("wave")) })
	if s0 == s1 {
		t.Fatal("cells must maintain separate series caches")
	}
}

func (a *application) findIndicatorByKind(kind string) *indicator {
	for i := range a.indicators {
		if a.indicators[i].Kind == kind {
			return &a.indicators[i]
		}
	}
	_ = time.Second
	return nil
}
