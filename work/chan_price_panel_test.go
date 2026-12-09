package main

import (
	"math"
	"path/filepath"
	"testing"
)

func TestChanPriceDock(t *testing.T) {
	a := withIndicators("chan")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.WatchDetail = false
	tt := newTester(a, true)
	before := a.area.W
	ind := &a.indicators[0]
	show := chanShowCallouts(ind.Params)
	click(t, tt, "价位")
	tt.Frame()
	tt.Frame()
	if !a.set.ChanPricePane || a.set.OrderBook || a.modalOpen() {
		t.Fatal("price dock must be non-modal in the order book slot")
	}
	if math.Abs(float64(before-a.area.W)-orderBookWidth) > 1.5 {
		t.Fatalf("expected dock width %d, before=%v after=%v", orderBookWidth, before, a.area.W)
	}
	if !tt.HasText("缠论分析") || !tt.HasText("后续走势预判") {
		t.Fatal("existing Chan detail not rendered in dock")
	}
	if chanShowCallouts(ind.Params) != show || !loadSettings(a.file).ChanPricePane {
		t.Fatal("dock switch modified chart settings or was not persisted")
	}
	click(t, tt, "价位")
	if a.set.ChanPricePane { t.Fatal("second click did not close dock") }
	click(t, tt, "价位")
	click(t, tt, "关闭缠论价位面板")
	if a.set.ChanPricePane { t.Fatal("header close did not close dock") }
	// Opening depth takes the same slot; opening levels stops depth.
	a.set.OrderBook = true
	a.toggleChanPricePane()
	if !a.set.ChanPricePane || a.set.OrderBook { t.Fatal("price dock did not replace depth") }
	a.toggleOrderBook()
	if a.set.ChanPricePane || !a.set.OrderBook { t.Fatal("depth did not replace price dock") }
	a.toggleOrderBook()
}

func TestChanPriceDockSettingsMutualExclusion(t *testing.T) {
	s := parseSettings([]byte(`{"ChanPricePane":true,"OrderBook":true}`))
	if !s.ChanPricePane || s.OrderBook {
		t.Fatal("conflicting persisted docks were not normalized")
	}
	s = parseSettings([]byte(`{"OrderBook":true}`))
	if s.ChanPricePane || !s.OrderBook {
		t.Fatal("legacy order book preference changed")
	}
}
