package main

import (
	"context"
	"math"
	"testing"
	"time"

	"candle/market"
	"candle/pine"
	"candle/wave"
)

func buildParityDailyMarketBars(n int) []market.Bar {
	out := make([]market.Bar, 0, n)
	day := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	price := 100.0
	for len(out) < n {
		if _, ok := wave.LookupCalendar("XNYS").SessionWindowFor(day); !ok {
			day = day.AddDate(0, 0, 1)
			continue
		}
		i := len(out)
		cycle := i % 36
		delta := 0.85
		switch {
		case cycle < 11:
			delta = 1.35
		case cycle < 18:
			delta = -1.1
		case cycle < 29:
			delta = 1.45
		default:
			delta = -1.2
		}
		o := price
		c := math.Max(10, o+delta)
		out = append(out, market.Bar{
			T: day.UnixMilli(), O: o, H: max(o, c) + 0.6, L: min(o, c) - 0.6, C: c, V: 1000,
		})
		price = c
		day = day.AddDate(0, 0, 1)
	}
	return out
}

func runNativeAndFullPineDaily(t *testing.T, dailyBars []market.Bar, src string) (wave.AnalysisResult, *pine.Machine, []wave.BarWaveState) {
	t.Helper()
	cfg := wave.DefaultConfig()
	rawDaily := marketBarsToWaveRawForSession(dailyBars, 86_400_000, "test", "XNYS", "", "1d")
	obs := time.UnixMilli(rawDaily[len(rawDaily)-1].CloseTime).Add(time.Minute)

	native, err := wave.Analyze(wave.AnalysisInput{
		Symbol:     "US:SPY",
		Calendar:   "XNYS",
		ObservedAt: obs,
		AsOf:       obs,
		Daily:      rawDaily,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}

	states, err := wave.EvaluateFullSeries(wave.FullSeriesInput{
		Symbol:     "US:SPY",
		Calendar:   "XNYS",
		Degree:     wave.Degree1D,
		Daily:      rawDaily,
		ChartBars:  rawDaily,
		ObservedAt: obs,
		LastClosed: true,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	times := make([]int64, len(dailyBars))
	for i, b := range dailyBars {
		times[i] = b.T
	}

	sc, err := pine.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	m := sc.Run(nil, dailyBars, nil, 0, pine.Env{
		Ticker:         "US:SPY",
		Calendar:       "XNYS",
		IntervalMs:     86_400_000,
		Period:         "D",
		WaveInterval:   "1d",
		WaveMode:       "full",
		WaveStates:     states,
		WaveStateTimes: times,
		LastClosed:     true,
		WaveConfig:     &cfg,
	})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	return native, m, states
}

func TestWaveNativePineDirectionParity(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	native, m, _ := runNativeAndFullPineDaily(t, bars, "//@version=6\nindicator(\"dir\")\nplot(wave.direction())")
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Active == nil {
		t.Fatal("expected active 1D native wave")
	}
	got := m.Plots[0][len(bars)-1]
	if got != float64(row.Active.Direction) {
		t.Fatalf("Pine direction=%v want Native=%d", got, row.Active.Direction)
	}
}

func TestWaveNativePinePhaseParity(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	src := `//@version=6
indicator("phase")
ph = wave.phase()
code = ph == "1" ? 1 : ph == "2" ? 2 : ph == "3" ? 3 : ph == "4" ? 4 : ph == "5" ? 5 : ph == "A" ? 6 : ph == "B" ? 7 : ph == "C" ? 8 : 0
plot(code)
`
	native, m, _ := runNativeAndFullPineDaily(t, bars, src)
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Active == nil {
		t.Fatal("expected active 1D native wave")
	}
	wantCode := map[string]float64{"1": 1, "2": 2, "3": 3, "4": 4, "5": 5, "A": 6, "B": 7, "C": 8}[row.Active.Label]
	got := m.Plots[0][len(bars)-1]
	if got != wantCode || wantCode == 0 {
		t.Fatalf("Pine phase code=%v want %v (%s)", got, wantCode, row.Active.Label)
	}
}

func TestWaveNativePineFibParity(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	src := `//@version=6
indicator("fib")
plot(wave.fib(0.382))
plot(wave.fib(0.618))
plot(wave.fib(1.618))
`
	native, m, _ := runNativeAndFullPineDaily(t, bars, src)
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Fibonacci == nil {
		t.Fatal("expected Native Fibonacci ruler")
	}
	want := map[float64]float64{}
	for _, lv := range row.Fibonacci.Levels {
		want[lv.Ratio] = lv.Price
	}
	last := len(bars) - 1
	for idx, r := range []float64{0.382, 0.618, 1.618} {
		got := m.Plots[idx][last]
		w := want[r]
		if math.Abs(got-w) > 1e-6 {
			t.Fatalf("wave.fib(%.3f) = %.6f, want Native %.6f", r, got, w)
		}
	}
}

func TestWaveNativePineTargetParity(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	src := `//@version=6
indicator("targets")
plot(wave.target(1))
plot(wave.target(2))
plot(wave.target(3))
`
	native, m, states := runNativeAndFullPineDaily(t, bars, src)
	last := len(bars) - 1
	st := states[last]
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Scenarios[0].Targets == nil {
		t.Fatal("expected visible Native scenario targets")
	}
	if !st.HasTarget1 || math.Abs(m.Plots[0][last]-st.Target1) > 1e-6 || math.Abs(m.Plots[1][last]-st.Target2) > 1e-6 {
		t.Fatalf("Pine targets=(%v,%v) vs Full=(%v,%v)", m.Plots[0][last], m.Plots[1][last], st.Target1, st.Target2)
	}
	t0, t1 := row.Scenarios[0].Targets[0], row.Scenarios[0].Targets[1]
	p0, p1 := m.Plots[0][last], m.Plots[1][last]
	if math.Abs(min(p0, p1)-t0) > 1e-6 || math.Abs(max(p0, p1)-t1) > 1e-6 {
		t.Fatalf("Pine target pair [%.4f, %.4f] != Native Scenarios[0] [%.4f, %.4f]", min(p0, p1), max(p0, p1), t0, t1)
	}
}

func TestWaveNativePineInvalidationParity(t *testing.T) {
	bars := buildParityDailyMarketBars(180)
	native, m, _ := runNativeAndFullPineDaily(t, bars, "//@version=6\nindicator(\"inv\")\nplot(wave.invalidation())")
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Active == nil {
		t.Fatal("expected active 1D native wave")
	}
	got := m.Plots[0][len(bars)-1]
	if math.Abs(got-row.Active.Invalidation.Price) > 1e-6 {
		t.Fatalf("Pine invalidation=%v want Native=%v", got, row.Active.Invalidation.Price)
	}
}

func TestWaveNativePineParentParity(t *testing.T) {
	// Generate 450 daily bars with sustained multi-week swings so Degree1W parent wave is active.
	bars := make([]market.Bar, 0, 450)
	day := time.Date(2023, 1, 3, 0, 0, 0, 0, time.UTC)
	price := 100.0
	for len(bars) < 450 {
		if _, ok := wave.LookupCalendar("XNYS").SessionWindowFor(day); !ok {
			day = day.AddDate(0, 0, 1)
			continue
		}
		i := len(bars)
		phase := i % 120
		delta := 0.9
		switch {
		case phase < 40:
			delta = 1.2
		case phase < 65:
			delta = -1.0
		case phase < 100:
			delta = 1.3
		default:
			delta = -1.1
		}
		o := price
		c := math.Max(10, o+delta)
		bars = append(bars, market.Bar{
			T: day.UnixMilli(), O: o, H: max(o, c) + 0.7, L: min(o, c) - 0.7, C: c, V: 1000,
		})
		price = c
		day = day.AddDate(0, 0, 1)
	}
	native, m, _ := runNativeAndFullPineDaily(t, bars, "//@version=6\nindicator(\"pdir\")\nplot(wave.parent_direction())")
	row := native.Levels[wave.Degree1D]
	if row == nil || row.Parent == nil {
		t.Fatal("expected 1D parent context")
	}
	got := m.Plots[0][len(bars)-1]
	parentRow := native.Levels[row.Parent.Level]
	if parentRow != nil && (parentRow.Status == "invalidated" || parentRow.Status == "conflict") {
		if !math.IsNaN(got) {
			t.Fatalf("invalidated parent exposed parent_direction=%v", got)
		}
		return
	}
	if got != float64(row.Parent.Direction) {
		t.Fatalf("Pine parent_direction=%v want Native=%d", got, row.Parent.Direction)
	}
}

func TestWavePineHistoricalStateParity(t *testing.T) {
	// Test end-to-end chart pane integration (async Full fetch + fail-closed loading) AND alert fail-closed!
	a := testApp()
	bars := buildParityDailyMarketBars(160)
	a.symbol = "US:SPY"
	a.interval = "1d"
	a.bars = slicesCloneBars(bars)

	var tasks []func()
	a.spawn = func(fn func()) { tasks = append(tasks, fn) }
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{
			fn: func(_ context.Context, sym, iv string, _ int64, _ int) ([]market.Bar, error) {
				if sym == "US:SPY" && iv == "1d" {
					return bars, nil
				}
				return nil, nil
			},
		}
	}

	sc, err := pine.Compile("//@version=6\nindicator(\"Wave Chart Full\")\nplot(wave.mode() == \"full\" ? 1 : 0, \"m\")\nplot(wave.direction(), \"d\")")
	if err != nil {
		t.Fatal(err)
	}
	kind := &indKind{key: "custom_wave", short: "CW", name: "CW", script: sc}
	ind := &indicator{ID: 77, Kind: kind.key}
	s := &series{}

	// Before worker runs: fail-closed ("unavailable", m=0, d=NaN).
	env, envKey := a.pineEnv()
	env, envKey = a.attachWaveFullEnv(kind, s, bars, env, envKey)
	if env.WaveMode != "full" || len(env.WaveStates) != 0 {
		t.Fatalf("expected fail-closed full mode while loading, got mode=%q states=%d", env.WaveMode, len(env.WaveStates))
	}
	s.update(kind, ind.Params, ind.Source, bars, a.gen, env, envKey, a)
	if s.vm.Plots[0][len(bars)-1] != 0 || !math.IsNaN(s.vm.Plots[1][len(bars)-1]) {
		t.Fatalf("loading state leaked Local values: modeFlag=%v dir=%v", s.vm.Plots[0][len(bars)-1], s.vm.Plots[1][len(bars)-1])
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 background Full-series worker, got %d", len(tasks))
	}

	// Execute worker + inline posted UI callback.
	tasks[0]()

	env2, envKey2 := a.pineEnv()
	env2, envKey2 = a.attachWaveFullEnv(kind, s, bars, env2, envKey2)
	s.update(kind, ind.Params, ind.Source, bars, a.gen, env2, envKey2, a)
	if s.vm.Plots[0][len(bars)-1] != 1 {
		t.Fatalf("expected Full mode active after load, got plot=%v", s.vm.Plots[0][len(bars)-1])
	}
	native, _, _ := runNativeAndFullPineDaily(t, bars, "//@version=6\nindicator(\"ref\")\nplot(wave.direction())")
	if s.vm.Plots[1][len(bars)-1] != float64(native.Levels[wave.Degree1D].Active.Direction) {
		t.Fatalf("chart Full direction %v != Native %d", s.vm.Plots[1][len(bars)-1], native.Levels[wave.Degree1D].Active.Direction)
	}

	// Alert evaluation on intraday symbol with NO cached MTF bars must fail-closed ("unavailable", never Local).
	al := &priceAlert{ID: 1, Symbol: "US:MSFT", Interval: "1h", IndKind: kind.key, Active: true}
	alertSeries := a.evalIndAlertSeries(al, 0, kind, bars, true)
	if alertSeries.vm.Plots[0][len(bars)-1] != 0 || !math.IsNaN(alertSeries.vm.Plots[1][len(bars)-1]) {
		t.Fatalf("alert with missing 1h MTF data fell back to Local: plots=(%v,%v)", alertSeries.vm.Plots[0][len(bars)-1], alertSeries.vm.Plots[1][len(bars)-1])
	}
}

func TestWaveReplayPineBatchParity(t *testing.T) {
	bars := buildParityDailyMarketBars(140)
	src := `//@version=6
indicator("Replay Batch Parity")
plot(wave.direction(), "d")
plot(wave.invalidation(), "inv")
plot(wave.target(1), "t1")
plot(wave.fib(0.618), "f618")
`
	cfg := wave.DefaultConfig()
	rawDaily := marketBarsToWaveRawForSession(bars, 86_400_000, "test", "XNYS", "", "1d")
	obs := time.UnixMilli(rawDaily[len(rawDaily)-1].CloseTime).Add(time.Minute)
	states, err := wave.EvaluateFullSeries(wave.FullSeriesInput{
		Symbol: "US:SPY", Calendar: "XNYS", Degree: wave.Degree1D,
		Daily: rawDaily, ChartBars: rawDaily, ObservedAt: obs, LastClosed: true,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	times := make([]int64, len(bars))
	for i, b := range bars {
		times[i] = b.T
	}
	sc, err := pine.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	batch := sc.Run(nil, bars, nil, 0, pine.Env{
		Ticker: "US:SPY", Calendar: "XNYS", IntervalMs: 86_400_000, Period: "D",
		WaveInterval: "1d", WaveMode: "full", WaveStates: states, WaveStateTimes: times, LastClosed: true, WaveConfig: &cfg,
	})

	// Step bar-by-bar using incremental sc.Run from prefix=40..N via EvaluateFullSeries on truncated bars.
	var inc *pine.Machine
	for cut := 40; cut <= len(bars); cut++ {
		prefixStates, err := wave.EvaluateFullSeries(wave.FullSeriesInput{
			Symbol: "US:SPY", Calendar: "XNYS", Degree: wave.Degree1D,
			Daily: rawDaily[:cut], ChartBars: rawDaily[:cut],
			ObservedAt: time.UnixMilli(rawDaily[cut-1].CloseTime), LastClosed: true,
		}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		from := cut - 1
		if inc == nil {
			from = 0
		}
		inc = sc.Run(inc, bars[:cut], nil, from, pine.Env{
			Ticker: "US:SPY", Calendar: "XNYS", IntervalMs: 86_400_000, Period: "D",
			WaveInterval: "1d", WaveMode: "full", WaveStates: prefixStates, WaveStateTimes: times[:cut], LastClosed: true, WaveConfig: &cfg,
		})
		for p := range batch.Plots {
			got := inc.Plots[p][cut-1]
			want := batch.Plots[p][cut-1]
			if (math.IsNaN(got) != math.IsNaN(want)) || (!math.IsNaN(got) && math.Abs(got-want) > 1e-6) {
				t.Fatalf("cut=%d plot=%d incremental=%v batch=%v", cut, p, got, want)
			}
		}
	}
}

func slicesCloneBars(in []market.Bar) []market.Bar {
	out := make([]market.Bar, len(in))
	copy(out, in)
	return out
}
