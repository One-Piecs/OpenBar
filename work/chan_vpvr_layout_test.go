package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestChanAnchoredLayoutAndNoVPVRShrinking(t *testing.T) {
	a := withIndicators(forkChanKind, "vpvr")
	a.chanShowPlan = true
	s := a.seriesFor(&a.indicators[0])
	n := len(a.bars)
	genIdx := n - 8
	s.planReady = true
	s.plans[0] = chanPlan{
		Long:           true,
		Status:         "waiting",
		Generated:      a.bars[genIdx].T,
		GeneratedIndex: genIdx,
		EntryLow:       100,
		EntryHigh:      101,
		Trigger:        100,
		Stop:           95,
		Target1:        110,
		Target2:        115,
	}

	to := n - 1
	plot := ui.Rect{X: 50, Y: 0, W: 800, H: 600}
	regions := a.vpvrRightRegions(plot)
	if len(regions) != 1 || regions[0].W != plot.W*0.3 {
		t.Fatalf("VPVR should keep full configured width with active Chan callouts, got %+v", regions)
	}
	a.indicators[1].Hidden = true
	if got := a.vpvrRightRegions(plot); len(got) != 0 {
		t.Fatalf("hidden VPVR should not reserve right region: %+v", got)
	}
	a.indicators[1].Hidden = false

	// Anchor resolution: matches Generated timestamp even without hint, falls back to last bar when unset.
	if got := chanPlanStartIndex(a.bars, s.plans[0]); got != genIdx {
		t.Fatalf("chanPlanStartIndex got %d want %d", got, genIdx)
	}
	unsetPlan := s.plans[0]
	unsetPlan.Generated, unsetPlan.GeneratedIndex = 0, 0
	if got := chanPlanStartIndex(a.bars, unsetPlan); got != n-1 {
		t.Fatalf("unset plan start index got %d want %d", got, n-1)
	}

	// Forecast anchor resolution uses frozen snapshot LastClosedTime.
	snapBar := n - 6
	snap := chanForecastSnapshot{
		Symbol:        a.symbol,
		Interval:      a.interval,
		Side:          "long",
		Status:        "waiting",
		Created:       time.Now().UnixMilli(),
		Through:       a.bars[n-1].T,
		Last:          savedBarFrom(a.bars[n-1]),
		Tail:          []savedChanBar{savedBarFrom(a.bars[n-1])},
		PreviousClose: a.bars[n-1].C,
		Forecast: chanForecast{
			Status:         "ready",
			Direction:      "long",
			LastClosedTime: a.bars[snapBar].T,
			Context:        chanForecastContext{Symbol: a.symbol, Interval: a.interval},
			Long: chanForecastSide{
				Side:              "long",
				Status:            "ready",
				TriggerRule:       "close-above",
				ZoneLow:           100,
				ZoneHigh:          101,
				TriggerPrice:      100,
				InvalidationPrice: 95,
				Targets:           [2]chanForecastLevel{{Price: 110}, {Price: 115}},
			},
		},
	}
	if got := chanForecastStartIndex(a.bars, snap.Forecast, snap); got != snapBar {
		t.Fatalf("chanForecastStartIndex got %d want %d", got, snapBar)
	}

	// Box tracks K-lines 1:1 on pan and enforces minimum readable width when zoomed out.
	v := view{spacing: 10, offset: 24}
	x0, x1 := chanBoxX(func(i int) float32 { return plot.X + v.x(i, plot.W, n) }, genIdx, n-1)
	wantW := float32((n-1+chanBoxForwardBars)-genIdx) * v.spacing
	if math.Abs(float64((x1-x0)-wantW)) > 0.01 {
		t.Fatalf("box width got %.2f want %.2f", x1-x0, wantW)
	}
	vPanned := v
	const panDX = float32(65)
	vPanned.pan(panDX)
	px0, px1 := chanBoxX(func(i int) float32 { return plot.X + vPanned.x(i, plot.W, n) }, genIdx, n-1)
	if math.Abs(float64((px0-x0)-panDX)) > 0.01 || math.Abs(float64((px1-x1)-panDX)) > 0.01 {
		t.Fatalf("box did not pan with candles: dx0=%.2f dx1=%.2f want %.2f", px0-x0, px1-x1, panDX)
	}
	zoomedOut := view{spacing: 1, offset: 10}
	zx0, zx1 := chanBoxX(func(i int) float32 { return plot.X + zoomedOut.x(i, plot.W, n) }, n-1, n-1)
	if zx1-zx0 < chanBoxMinWidth-0.01 {
		t.Fatalf("zoomed-out box width %.2f < min %d", zx1-zx0, chanBoxMinWidth)
	}

	// Vertical de-overlap keeps spaced tags exact and prevents collision on compressed levels.
	spaced := []chanZoneTag{
		{actualY: 100, pillH: 20},
		{actualY: 160, pillH: 20},
		{actualY: 220, pillH: 20},
	}
	layoutChanTagYs(spaced, 10, 500)
	for i, tag := range spaced {
		if math.Abs(float64(tag.drawY-tag.actualY)) > 0.01 {
			t.Fatalf("spaced tag %d shifted unexpectedly: drawY=%.2f actualY=%.2f", i, tag.drawY, tag.actualY)
		}
	}
	compressed := []chanZoneTag{
		{actualY: 150, pillH: 20},
		{actualY: 152, pillH: 20},
		{actualY: 154, pillH: 20},
		{actualY: 156, pillH: 20},
	}
	layoutChanTagYs(compressed, 10, 500)
	for i := 1; i < len(compressed); i++ {
		minGap := (compressed[i-1].pillH+compressed[i].pillH)/2 + chanTagGap
		if compressed[i].drawY-compressed[i-1].drawY < minGap-0.01 {
			t.Fatalf("compressed tags %d and %d overlap: %.2f vs %.2f", i-1, i, compressed[i-1].drawY, compressed[i].drawY)
		}
	}

	// Terminal plans remain hidden and historical viewport left of startIdx stays inactive.
	for _, status := range []string{"invalidated", "target"} {
		s.plans[0].Status = status
		if a.chanCalloutsActive(to) {
			t.Fatalf("%s plan still active", status)
		}
		lo, hi := a.chanOverlayRange(&a.indicators[0], s, to, len(a.bars), 100, 101, false)
		if lo != 100 || hi != 101 {
			t.Fatalf("%s plan widened price range: [%v, %v]", status, lo, hi)
		}
	}
	s.plans[0].Status = "triggered"
	if !a.chanCalloutsActive(to) {
		t.Fatal("triggered plan must remain active")
	}
	if a.chanCalloutsActive(genIdx - 1) {
		t.Fatal("viewport before plan anchor should not activate callouts")
	}
	a.indicators[0].Hidden = true
	if a.chanCalloutsActive(to) {
		t.Fatal("hidden chan indicator should keep callouts inactive")
	}
}

func TestChanTradeVisualEnglishNoChinese(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	format := func(v float64) string { return formatPrice(v, 2) }
	bg := mygostyle.Hex("#ffffff")

	checkNoHan := func(kind string, vis chanTradeVisual) {
		t.Helper()
		if han(vis.header) {
			t.Fatalf("%s header has Chinese: %q", kind, vis.header)
		}
		if han(vis.rewardLabel) {
			t.Fatalf("%s rewardLabel has Chinese: %q", kind, vis.rewardLabel)
		}
		if han(vis.riskLabel) {
			t.Fatalf("%s riskLabel has Chinese: %q", kind, vis.riskLabel)
		}
		if len(vis.tags) == 0 {
			t.Fatalf("%s produced no tags", kind)
		}
		for _, tag := range vis.tags {
			if strings.TrimSpace(tag.text) == "" || han(tag.text) {
				t.Fatalf("%s tag invalid/Chinese: %q", kind, tag.text)
			}
		}
	}

	longPlan := chanPlan{Long: true, Status: "waiting", EntryLow: 54.48, EntryHigh: 54.48, Trigger: 54.48, Stop: 54.37, Target1: 54.65, Target2: 54.82}
	shortPlan := chanPlan{Long: false, Status: "triggered", EntryLow: 99.5, EntryHigh: 100.0, Trigger: 100.0, Stop: 105.0, Target1: 92.5, Target2: 85.0}
	checkNoHan("long plan", chanPlanVisual(longPlan, 10, 20, format, bg))
	checkNoHan("short plan", chanPlanVisual(shortPlan, 10, 20, format, bg))

	f := chanForecast{
		Status:     "ready",
		Direction:  "long",
		Support:    &chanForecastLevel{Price: 50, Estimated: true},
		Resistance: &chanForecastLevel{Price: 60, Estimated: false},
		Long: chanForecastSide{
			Side: "long", Status: "ready", Kind: "breakout", TriggerRule: "close-above",
			ZoneLow: 54.48, ZoneHigh: 54.60, TriggerPrice: 54.50, InvalidationPrice: 53.00,
			Targets: [2]chanForecastLevel{{Price: 56.75, Estimated: true}, {Price: 59.00, Estimated: true}},
		},
		Short: chanForecastSide{
			Side: "short", Status: "ready", Kind: "breakdown", TriggerRule: "close-below",
			ZoneLow: 52.00, ZoneHigh: 52.50, TriggerPrice: 52.20, InvalidationPrice: 54.00,
			Targets: [2]chanForecastLevel{{Price: 49.50}, {Price: 46.80}},
		},
	}
	checkNoHan("forecast long", chanForecastVisual(f, &f.Long, chanForecastSnapshot{Status: "waiting"}, 10, 20, format, bg))
	checkNoHan("forecast short alt", chanForecastVisual(f, &f.Short, chanForecastSnapshot{Status: "triggered"}, 10, 20, format, bg))
	checkNoHan("forecast neutral", chanForecastVisual(f, nil, chanForecastSnapshot{}, 10, 20, format, bg))
}

func TestChanVPVRPreview(t *testing.T) {
	a := withIndicators(forkChanKind, "vpvr")
	a.set.Chart.WatchDetail = false
	a.chanShowPlan = true
	a.view = view{spacing: 14, offset: 24}
	s := a.seriesFor(&a.indicators[0])
	n := len(a.bars)
	genIdx := n - 8
	price := a.bars[n-1].C
	s.planReady = true
	s.plans[0] = chanPlan{
		Long: true, Status: "waiting", Generated: a.bars[genIdx].T, GeneratedIndex: genIdx,
		EntryLow: price * 0.999, EntryHigh: price * 1.001, Trigger: price,
		Stop: price * 0.998, Target1: price * 1.003, Target2: price * 1.006,
	}
	tt := newTester(a, false)
	tt.Frame()
	shot(t, tt, "chan-vpvr-anchored")
}

func TestChanShortAndForecastPreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		// Short plan
		a := withIndicators(forkChanKind)
		a.set.Chart.WatchDetail = false
		a.chanShowPlan = true
		a.chanShort = true
		a.view = view{spacing: 12, offset: 22}
		s := a.seriesFor(&a.indicators[0])
		n := len(a.bars)
		genIdx := n - 6
		price := a.bars[n-1].C
		s.planReady = true
		s.plans[1] = chanPlan{
			Long: false, Status: "triggered", Generated: a.bars[genIdx].T, GeneratedIndex: genIdx,
			EntryLow: price * 0.999, EntryHigh: price * 1.001, Trigger: price,
			Stop: price * 1.002, Target1: price * 0.997, Target2: price * 0.994,
		}
		tt := newTester(a, dark)
		tt.Frame()

		// Directional forecast with frozen snapshot
		a.chanShowPlan = false
		s.forecast = chanForecast{
			Status:         "ready",
			Direction:      "long",
			LastClosedTime: a.bars[genIdx].T,
			Context:        chanForecastContext{Symbol: a.symbol, Interval: a.interval},
			Long: chanForecastSide{
				Side: "long", Status: "ready", Kind: "pullback", TriggerRule: "touch-then-close-above",
				ZoneLow: price * 0.998, ZoneHigh: price * 1.000, TriggerPrice: price * 0.999,
				InvalidationPrice: price * 0.996,
				Targets:           [2]chanForecastLevel{{Price: price * 1.003}, {Price: price * 1.006}},
			},
		}
		s.forecastSnapshot = chanForecastSnapshot{
			Symbol: a.symbol, Interval: a.interval, Side: "long", Status: "waiting",
			Created: time.Now().UnixMilli(), Through: a.bars[n-1].T,
			PreviousClose: price, Last: savedBarFrom(a.bars[n-1]), Tail: []savedChanBar{savedBarFrom(a.bars[n-1])},
			Forecast: s.forecast,
		}
		tt.Frame()

		// Neutral forecast
		s.forecast.Direction = "neutral"
		s.forecast.Long = chanForecastSide{}
		s.forecast.Support = &chanForecastLevel{Price: price * 0.997}
		s.forecast.Resistance = &chanForecastLevel{Price: price * 1.003, Estimated: true}
		s.forecastSnapshot = chanForecastSnapshot{}
		tt.Frame()
	}
}

func TestChanReplayOverlayPreview(t *testing.T) {
	a := withIndicators(forkChanKind)
	a.set.Chart.WatchDetail = false
	a.chanShowPlan = true
	a.view = view{spacing: 12, offset: 22}
	a.replay.active = true
	last := a.bars[len(a.bars)-1]
	a.replay.sim.Pos = paperPosition{Side: 1, Qty: 1, Entry: last.C, Time: last.T}
	s := a.seriesFor(&a.indicators[0])
	genIdx := len(a.bars) - 6
	s.planReady = true
	s.plans[0] = chanPlan{
		Long: true, Status: "waiting", Generated: a.bars[genIdx].T, GeneratedIndex: genIdx,
		EntryLow: last.C * 0.999, EntryHigh: last.C * 1.001, Trigger: last.C,
		Stop: last.C * 0.998, Target1: last.C * 1.002, Target2: last.C * 1.004,
	}
	tt := newTester(a, false)
	tt.Frame()
	shot(t, tt, "chan-replay-anchored")
}
