package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
	"candle/wave"
)

func TestWaveIndicatorsRegisteredAndSearchable(t *testing.T) {
	if k, ok := kindOf("wave"); !ok || k.category != structureCategory {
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
		a := withIndicators(forkChanKind, "wave", "autofib")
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

func TestWaveSettingsPersistenceAndWorkspaceBundle(t *testing.T) {
	set := defaultSettings()
	set.Wave.Preset = string(wave.PresetMacro)
	set.Wave.MinGap = 3
	set.Wave.ATRLength = 21
	set.Wave.AllowETFOverlap = true
	set.Wave.Factors["1D"] = 2.7
	set.Wave.RetracementRatios = []float64{0.382, 0.5, 0.618}

	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	parsed := parseSettings(raw)
	if parsed.Wave.Preset != string(wave.PresetMacro) || parsed.Wave.MinGap != 3 ||
		parsed.Wave.ATRLength != 21 || !parsed.Wave.AllowETFOverlap || parsed.Wave.Factors["1D"] != 2.7 {
		t.Fatalf("wave preferences lost on parseSettings roundtrip: %+v", parsed.Wave)
	}
	cfg := parsed.Wave.toWaveConfig()
	if cfg.Factor(wave.Degree1D) != 2.7 || cfg.MinGap != 3 || cfg.ATRLength != 21 || !cfg.AllowETFOverlap {
		t.Fatalf("toWaveConfig mismatch: %+v", cfg)
	}

	// Bundle export preserves Wave preferences while stripping machineOwn credentials.
	a := testAppFrom(parsed)
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	bBytes, _, err := a.bundle(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var b configBundle
	if err := json.Unmarshal(bBytes, &b); err != nil {
		t.Fatal(err)
	}
	restored := parseSettings(b.Settings)
	if restored.Wave.Factors["1D"] != 2.7 || len(restored.Charts[0].Indicators) != 1 || restored.Charts[0].Indicators[0].Kind != "wave" {
		t.Fatalf("bundle roundtrip lost wave settings/indicator: %+v", restored.Wave)
	}
}

func TestWaveDetailPanelAndPresetSwitch(t *testing.T) {
	a := withIndicators("wave")
	a.set.Chart.WatchDetailH = 600
	tt := newTester(a, false)
	tt.Frame()
	tt.Frame()

	// By default Quote tab does not stack Wave details inside it; dedicated Wave tab does.
	if !tt.HasText("行情") || !tt.HasText("波浪") {
		t.Fatalf("expected 行情 and 波浪 tabs in market detail, got %v", tt.Texts())
	}
	if tt.HasText("多周期串联") {
		t.Fatalf("wave panel must not stack inside Quote tab: %v", tt.Texts())
	}

	click(t, tt, "波浪")
	if !a.set.WavePane || a.detailTab != detailTabQuote {
		t.Fatal("Wave launcher must open the independent dock without selecting a detail tab")
	}
	for _, tc := range []struct {
		tab    string
		labels []string
	}{{"总览", []string{"自动斐波那契", "缠波结构共振"}}, {"结构", []string{"多周期串联", "自动斐波那契"}}, {"推演", []string{"条件走势方案"}}} {
		click(t, tt, tc.tab)
		tt.Frame()
		tt.Frame()
		for _, want := range tc.labels {
			if !tt.HasText(want) {
				t.Fatalf("missing %s on %s", want, tc.tab)
			}
		}
	}
	click(t, tt, "总览")
	tt.Frame()
	click(t, tt, "分析设置")
	tt.Frame()
	// Switch sensitivity preset to Fine via right panel button.
	click(t, tt, "精细")
	tt.Frame()
	tt.Frame()
	ind := a.findIndicatorByKind("wave")
	if ind == nil || ind.Params[0] != 1 || ind.Params[2] != 1 {
		t.Fatalf("expected preset switched to Fine (idx=1, gap=1), got %+v", ind.Params)
	}

	// Switch to English locale and ensure zero Chinese in panel.
	lang.Set("en")
	defer lang.Set("")
	a.publishUI()
	tt.Frame()
	tt.Frame()
	for _, tc := range []struct {
		tab    string
		labels []string
	}{{"Overview", []string{"Wave", "Auto Fibonacci"}}, {"Structure", []string{"Multi-Degree Chain", "Auto Fibonacci"}}, {"Scenarios", []string{"Conditional Scenarios"}}, {"Tracking", []string{"Wave Status"}}} {
		click(t, tt, tc.tab)
		tt.Frame()
		tt.Frame()
		for _, want := range tc.labels {
			if !tt.HasText(want) {
				t.Fatalf("missing English %q on %s", want, tc.tab)
			}
		}
		for _, text := range tt.Texts() {
			if han(text) {
				t.Fatalf("unexpected Chinese text: %q", text)
			}
		}
	}

	// Removing wave while on Wave tab automatically falls back to Quote tab.
	a.indicators = nil
	tt.Frame()
	tt.Frame()
	if a.detailTab != detailTabQuote {
		t.Fatalf("expected detailTab fallback to detailTabQuote, got %v", a.detailTab)
	}
}

func TestWaveCaptureScreenshots(t *testing.T) {
	if os.Getenv("CANDLE_SHOTS") == "" {
		t.Skip("CANDLE_SHOTS names no folder")
	}

	newSizedTester := func(a *application, dark bool) *ui.Tester {
		tt := ui.NewTester(a.render, 1440, 900)
		tt.SetTitleBar(ui.TitleBar{Height: titleBarHeight, Right: 138})
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		return tt
	}

	// 1. Dark theme: EW + AutoFib + dedicated Wave tab.
	a1 := withIndicators("wave", "autofib")
	a1.set.Chart.WatchDetailH = 600
	a1.set.WavePane = true
	tt1 := newSizedTester(a1, true)
	shot(t, tt1, "wave_dark_overlay")

	// 2. Light theme: EW + AutoFib + dedicated Wave tab.
	a2 := withIndicators("wave", "autofib")
	a2.set.Chart.WatchDetailH = 600
	a2.set.WavePane = true
	tt2 := newSizedTester(a2, false)
	shot(t, tt2, "wave_light_overlay")

	// 3. Dark theme: Chan + Wave coexistence, independent tabs & Confluence card.
	a3 := withIndicators(forkChanKind, "wave")
	a3.set.Chart.WatchDetailH = 740
	a3.set.WavePane = true
	tt3 := newSizedTester(a3, true)
	for range 4 {
		tt3.Scroll(testPoint(1320, 650), 0, 320)
		tt3.Frame()
	}
	shot(t, tt3, "wave_chan_coexist")

	// 4. English locale: EW + AutoFib + dedicated Wave English tab.
	lang.Set("en")
	a4 := withIndicators("wave", "autofib")
	a4.set.Chart.WatchDetailH = 600
	a4.set.WavePane = true
	tt4 := newSizedTester(a4, true)
	shot(t, tt4, "wave_english_ui")
	lang.Set("")

	// 5. Replay + frozen Wave snapshot isolation on Wave tab.
	a5 := withIndicators("wave")
	a5.set.Chart.WatchDetailH = 680
	a5.set.WavePane = true
	a5.cutAt(420)
	a5.replayStep(2)
	tt5 := newSizedTester(a5, true)
	tt5.Scroll(testPoint(1320, 650), 0, 720)
	tt5.Frame()
	shot(t, tt5, "wave_replay_snapshot")
}

func TestWaveMultiDegreeHoverNoLayoutJitter(t *testing.T) {
	a := testApp()
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	a.spawn = func(fn func()) { fn() }
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	a.bars = makeClosedMarketBars(240, 3_600_000, 0)
	a.set.Chart.WatchDetailH = 720
	a.set.WavePane = true

	tt := newTester(a, true)
	tt.MoveTo(testPoint(0, 0))
	tt.Frame()
	tt.Frame()

	ind := a.findIndicatorByKind("wave")
	s := a.seriesFor(ind)
	res, ok := a.displayWaveResult(s)
	if !ok || len(res.Order) < 4 {
		t.Fatalf("expected multi-degree wave result, ok=%v order=%v", ok, res.Order)
	}
	selDeg := a.selectedWaveDegree(res)
	click(t, tt, "结构")
	tt.Frame()
	click(t, tt, "分析设置")
	tt.Frame()
	tt.Frame()
	watchLabels := []string{"精细", "标准", "宏观", "自动", "线性", "对数"}
	var hoverTarget string
	for _, d := range res.Order {
		lbl := string(d)
		if _, found := tt.Find(lbl); found {
			watchLabels = append(watchLabels, lbl)
			if d != selDeg && hoverTarget == "" {
				hoverTarget = lbl
			}
		}
	}
	if hoverTarget == "" {
		t.Fatalf("expected at least one visible unselected degree button in %v", res.Order)
	}

	baseline := make(map[string]ui.Rect, len(watchLabels))
	for _, lbl := range watchLabels {
		r, found := tt.Find(lbl)
		if !found {
			t.Fatalf("expected visible Wave control %q", lbl)
		}
		baseline[lbl] = r
	}

	assertUnchanged := func(step string, labels []string) {
		t.Helper()
		for _, lbl := range labels {
			got, found := tt.Find(lbl)
			if !found {
				t.Fatalf("%s: %q disappeared", step, lbl)
			}
			want := baseline[lbl]
			if math.Abs(float64(got.X-want.X)) > 0.01 ||
				math.Abs(float64(got.Y-want.Y)) > 0.01 ||
				math.Abs(float64(got.W-want.W)) > 0.01 ||
				math.Abs(float64(got.H-want.H)) > 0.01 {
				t.Fatalf("%s: layout shifted for %q: got=%+v want=%+v", step, lbl, got, want)
			}
		}
	}

	rDeg := baseline[hoverTarget]
	tt.MoveTo(testPoint(rDeg.X+rDeg.W/2, rDeg.Y+rDeg.H/2))
	tt.Frame()
	assertUnchanged("hover degree "+hoverTarget, watchLabels)

	for _, lbl := range []string{"精细", "对数"} {
		rBtn := baseline[lbl]
		tt.MoveTo(testPoint(rBtn.X+rBtn.W/2, rBtn.Y+rBtn.H/2))
		tt.Frame()
		assertUnchanged("hover toggle "+lbl, watchLabels)
	}
}

func TestWaveBusyRefreshKeepsMTFAndScroll(t *testing.T) {
	a := testApp()
	a.interval = "1m"
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	nowMin := time.Now().UnixMilli() / 60_000 * 60_000
	a.clock = nowMin + 30_000 - time.Now().UnixMilli()
	bars := fakeBars(120, 60_000)
	shift := nowMin - bars[len(bars)-1].T
	for i := range bars {
		bars[i].T += shift
	}
	a.bars = bars
	a.set.Chart.WatchDetailH = 520
	a.set.WavePane = true

	// The compact structure page needs a short viewport to exercise overflow.
	tt := ui.NewTester(a.render, 1320, 420)
	tt.SetTitleBar(ui.TitleBar{Height: tabBarHeight, Right: 138})
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	a.set.WavePane = true
	tt.Frame()
	if len(jobs) != 1 {
		t.Fatalf("expected 1 initial wave worker, got %d", len(jobs))
	}
	jobs[0]()
	tt.Frame()
	tt.Frame()

	ind := a.findIndicatorByKind("wave")
	s := a.seriesFor(ind)
	if s.wave == nil || s.wave.hasLocal || !s.wave.hasResult || s.wave.resultRequestID != s.wave.latestRequestID {
		t.Fatalf("unexpected 1m post-MTF state: %+v", s.wave)
	}
	click(t, tt, "结构")
	tt.Frame()
	click(t, tt, "分析设置")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("多周期串联") || !tt.HasText("3M") || !tt.HasText("1M") || !tt.HasText("1H") {
		t.Fatalf("expected full MTF cards on Wave tab, got %v", tt.Texts())
	}

	rAnchor0, ok := tt.Find("3M")
	if !ok {
		t.Fatal("missing 3M card before scroll")
	}
	rDegree0, ok := tt.Find("1D")
	if !ok {
		t.Fatal("missing 1D degree row before scroll")
	}
	tt.Scroll(testPoint(rAnchor0.X+rAnchor0.W/2, rAnchor0.Y+rAnchor0.H/2), 0, 120)
	tt.Frame()
	tt.Frame()

	rDegreeScrolled, ok := tt.Find("1D")
	if !ok || rDegreeScrolled.Y >= rDegree0.Y-20 {
		t.Fatalf("expected detail-content to scroll upward: before=%+v after=%+v ok=%v", rDegree0, rDegreeScrolled, ok)
	}

	// The structure page scrolls its controls with its content. Change the same preset
	// programmatically here to test refresh without altering scroll position;
	// the actual preset click is covered by TestWaveDetailPanelAndPresetSwitch.
	switchWaveIndicatorPreset(ind, wavePresetForChoice(1))
	s.wave.syncKey = ""
	a.refreshAnalysisUI()
	a.cell.repaintData()
	tt.Frame()
	if len(jobs) != 2 || !s.wave.busy || s.wave.resultRequestID == s.wave.latestRequestID {
		t.Fatalf("expected in-flight refresh on preset change: jobs=%d busy=%v req=%d/%d",
			len(jobs), s.wave.busy, s.wave.resultRequestID, s.wave.latestRequestID)
	}
	if got := waveAnalysisStatus(s.wave); got != "波浪结果等待更新" {
		t.Fatalf("expected pending update status, got %q", got)
	}
	if !tt.HasText("多周期串联") || !tt.HasText("3M") || !tt.HasText("1H") {
		t.Fatalf("Wave tab collapsed during busy MTF refresh: %v", tt.Texts())
	}
	rDegreeBusy, ok := tt.Find("1D")
	if !ok || math.Abs(float64(rDegreeBusy.Y-rDegreeScrolled.Y)) > 1.0 {
		t.Fatalf("scroll position jumped during busy MTF refresh: scrolled=%+v busy=%+v ok=%v", rDegreeScrolled, rDegreeBusy, ok)
	}

	// Verify strict cross-symbol isolation while busy.
	a.symbol = "ETHUSDT"
	a.gen++
	if _, ok := a.displayWaveResult(s); ok {
		t.Fatal("displayWaveResult leaked stale symbol result after symbol switch while busy")
	}
}

func TestWaveWorkspaceNavigationPreservesAnalysis(t *testing.T) {
	a := withIndicators("wave")
	a.set.WavePane = true
	tt := newTester(a, true)
	tt.Frame()
	tt.Frame()
	ind := a.findIndicatorByKind("wave")
	state := a.seriesFor(ind).wave
	if state == nil {
		t.Fatal("missing initialized Wave state")
	}
	before := append([]float64(nil), ind.Params...)
	for _, tc := range []struct {
		label string
		page  waveWorkspacePage
	}{{"结构", waveWorkspaceStructure}, {"推演", waveWorkspaceScenario}, {"跟踪", waveWorkspaceTracking}, {"总览", waveWorkspaceOverview}} {
		state.hasConfluenceRes = false
		click(t, tt, tc.label)
		tt.Frame()
		tt.Frame()
		if a.waveWorkspacePage != tc.page || a.seriesFor(ind).wave != state || !a.set.WavePane {
			t.Fatal("navigation reset Wave state")
		}
		if !state.hasConfluenceRes {
			t.Fatal("navigation disabled confluence cache refresh")
		}
		for i, v := range before {
			if ind.Params[i] != v {
				t.Fatal("navigation changed indicator parameters")
			}
		}
	}
}
