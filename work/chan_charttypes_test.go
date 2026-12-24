package main

import (
	"testing"
	"time"

	"candle/market"
)

func TestTransformedBarsKeepMarketSessions(t *testing.T) {
	bars := []market.Bar{
		{T: 1000, O: 100, H: 101, L: 99, C: 100, V: 1, Session: "Pre"},
		{T: 2000, O: 100, H: 103, L: 100, C: 103, V: 1, Session: "Regular"},
	}
	ha := heikinAshiBars(bars)
	if ha[0].Session != "Pre" || ha[1].Session != "Regular" {
		t.Fatalf("Heikin Ashi lost sessions: %+v", ha)
	}
	bricks, _ := renkoBars(bars, 1, false)
	for _, brick := range bricks {
		if brick.Session != "Regular" {
			t.Fatalf("Renko brick lost its source session: %+v", brick)
		}
	}
}

func TestChanAnalysisUsesRawBarsOnRenko(t *testing.T) {
	a := withIndicators(forkChanKind, "ma")
	a.interval = "1m"
	a.bars = fakeBars(120, 60_000)
	a.set.Chart.Type = "renko"
	a.set.Chart.RenkoBox = 1000
	display, _ := a.displayBars()
	closed, _ := splitChanBars(a.bars, a.interval, time.Now().UnixMilli()+a.clock, false)
	if len(display) == len(closed) {
		t.Fatal("fixture does not distinguish bricks from candles")
	}
	if n := a.seriesFor(&a.indicators[0]).n; n != len(closed) {
		t.Fatalf("Chan used %d bars; want %d closed raw candles", n, len(closed))
	}
	if n := a.seriesFor(&a.indicators[1]).n; n != len(display) {
		t.Fatalf("MA used %d bars; want %d bricks", n, len(display))
	}
	tt := newTester(a, true)
	openChanPriceDock(t, tt, a, "价位")
	if !tt.HasText("砖形图暂不显示缠论结构线，方案仍按原始K线计算。") {
		t.Fatal("missing Renko Chan explanation")
	}
}
