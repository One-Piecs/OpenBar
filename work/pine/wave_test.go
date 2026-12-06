package pine

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

// waveZigZagBars generates deterministic 1H synthetic bars with clean alternating swings
// so ATR-based pivots, 1..5/A..C candidates, Fib rulers, and parent 4H waves activate reliably.
func waveZigZagBars(n int) []market.Bar {
	if n < 2 {
		n = 2
	}
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	out := make([]market.Bar, n)
	price := 100.0
	for i := range n {
		cycle := i % 48
		delta := 0.85
		switch {
		case cycle < 14:
			delta = 1.25
		case cycle < 22:
			delta = -0.95
		case cycle < 38:
			delta = 1.35
		default:
			delta = -1.10
		}
		o := price
		c := math.Max(10.0, o+delta)
		hi := math.Max(o, c) + 0.6
		lo := math.Min(o, c) - 0.6
		out[i] = market.Bar{
			T: base + int64(i)*3_600_000,
			O: o,
			H: hi,
			L: lo,
			C: c,
			V: 1200 + float64(i%7)*100,
		}
		price = c
	}
	return out
}

func runWavePine(t *testing.T, src string, bars []market.Bar, env Env) *Machine {
	t.Helper()
	s, err := Compile(src)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	m := s.Run(nil, bars, nil, 0, env)
	if m.Err != nil {
		t.Fatalf("Run failed: %v", m.Err)
	}
	return m
}

func TestWaveBuiltinsNoNameCollisionsAndAutocomplete(t *testing.T) {
	names := Names()
	want := []string{
		"wave.mode(",
		"wave.ready(",
		"wave.direction(",
		"wave.phase(",
		"wave.confirmed(",
		"wave.invalidation(",
		"wave.target(",
		"wave.fib(",
		"wave.parent_direction(",
	}
	for _, w := range want {
		if !slices.Contains(names, w) {
			t.Fatalf("missing %s from Names()", w)
		}
	}
	if _, exists := builtinVars["wave"]; exists {
		t.Fatal("builtinVars unexpectedly defines wave")
	}
	for fn := range builtinFuncs {
		if strings.HasPrefix(fn, "wave.") && preludeFuncs()[fn] != nil {
			t.Fatalf("prelude collides with wave builtin %s", fn)
		}
	}
}

func TestWavePineFullContextMissingData(t *testing.T) {
	bars := waveZigZagBars(4)
	m := runWavePine(t, "indicator(\"Wave mode\")\nplot(wave.direction())", bars, Env{
		Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", WaveInterval: "1h", Calendar: "24/7", WaveMode: "full",
	})
	if got := waveAnalysisMode(m); got != "unavailable" {
		t.Fatalf("mode without aligned Full states = %q", got)
	}
	if !math.IsNaN(m.Plots[0][len(bars)-1]) {
		t.Fatalf("missing Full context leaked a Local direction: %v", m.Plots[0][len(bars)-1])
	}
}

func TestWavePineFullContextUsesAlignedHistoricalStates(t *testing.T) {
	bars := waveZigZagBars(3)
	states := make([]wave.BarWaveState, len(bars))
	times := make([]int64, len(bars))
	for i, b := range bars {
		times[i] = b.T
		states[i] = wave.BarWaveState{Ready: true, Direction: -1, Phase: "4", Status: "active"}
	}
	m := runWavePine(t, "indicator(\"Wave mode\")\nplot(wave.direction())", bars, Env{
		Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", WaveMode: "full", WaveStates: states, WaveStateTimes: times,
	})
	if got := waveAnalysisMode(m); got != "full" {
		t.Fatalf("injected Full mode = %q", got)
	}
	for i, got := range m.Plots[0] {
		if got != -1 {
			t.Fatalf("bar %d injected direction = %v, want -1", i, got)
		}
	}
	badTimes := slices.Clone(times)
	badTimes[1]++
	m = runWavePine(t, "indicator(\"Wave mode\")\nplot(wave.direction())", bars, Env{
		Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", WaveMode: "full", WaveStates: states, WaveStateTimes: badTimes,
	})
	if got := waveAnalysisMode(m); got != "unavailable" {
		t.Fatalf("misaligned Full state mode = %q", got)
	}
}

func TestWaveBuiltinsValuesHistoryAndShortBars(t *testing.T) {
	src := `//@version=6
indicator("Wave Builtin Probe")
r = wave.ready()
d = wave.direction()
c = wave.confirmed()
inv = wave.invalidation()
t1 = wave.target(1)
t2 = wave.target(2)
t3 = wave.target(3)
f618 = wave.fib(0.618)
f1618 = wave.fib(1.618)
pdir = wave.parent_direction()
ph = wave.phase()
phaseCode = ph == "1" ? 1 : ph == "2" ? 2 : ph == "3" ? 3 : ph == "4" ? 4 : ph == "5" ? 5 : ph == "A" ? 6 : ph == "B" ? 7 : ph == "C" ? 8 : 0
dPrev = d[1]
plot(r ? 1 : 0, "ready")
plot(d, "dir")
plot(c ? 1 : 0, "confirmed")
plot(inv, "inv")
plot(t1, "t1")
plot(t2, "t2")
plot(t3, "t3")
plot(f618, "f618")
plot(f1618, "f1618")
plot(pdir, "pdir")
plot(phaseCode, "phase")
plot(dPrev, "dPrev")
`
	env := Env{Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", LastClosed: true, DayOf: func(t int64) int64 { return (t / 86_400_000) * 86_400_000 }}

	// Short bars (< ATR warmup): ready=false, direction/invalidation/target/fib/parent=na, phase="".
	shortBars := waveZigZagBars(8)
	mShort := runWavePine(t, src, shortBars, env)
	for i := range shortBars {
		if mShort.Plots[0][i] != 0 {
			t.Fatalf("bar %d short ready=%v want 0", i, mShort.Plots[0][i])
		}
		if !math.IsNaN(mShort.Plots[1][i]) || !math.IsNaN(mShort.Plots[3][i]) || !math.IsNaN(mShort.Plots[4][i]) || !math.IsNaN(mShort.Plots[7][i]) {
			t.Fatalf("bar %d expected NaN when unready: dir=%v inv=%v t1=%v fib=%v", i, mShort.Plots[1][i], mShort.Plots[3][i], mShort.Plots[4][i], mShort.Plots[7][i])
		}
		if mShort.Plots[10][i] != 0 {
			t.Fatalf("bar %d expected empty phase code 0, got %v", i, mShort.Plots[10][i])
		}
	}

	// Full zigzag series: verify active ready, confirmed, phase, targets, fibs, parent_direction, and [1] history.
	fullBars := waveZigZagBars(320)
	m := runWavePine(t, src, fullBars, env)
	sawReady, sawConfirmed, sawParent, sawFib, sawTarget, sawPhase := false, false, false, false, false, false
	for i := range fullBars {
		if m.Plots[0][i] == 1 {
			sawReady = true
			if math.IsNaN(m.Plots[1][i]) || (m.Plots[1][i] != 1 && m.Plots[1][i] != -1) {
				t.Fatalf("bar %d ready but direction=%v", i, m.Plots[1][i])
			}
			if math.IsNaN(m.Plots[3][i]) || m.Plots[3][i] <= 0 {
				t.Fatalf("bar %d ready but inv=%v", i, m.Plots[3][i])
			}
		}
		if m.Plots[2][i] == 1 {
			sawConfirmed = true
		}
		if !math.IsNaN(m.Plots[4][i]) && m.Plots[4][i] > 0 {
			sawTarget = true
		}
		if !math.IsNaN(m.Plots[7][i]) && m.Plots[7][i] > 0 && !math.IsNaN(m.Plots[8][i]) {
			sawFib = true
		}
		if !math.IsNaN(m.Plots[9][i]) && (m.Plots[9][i] == 1 || m.Plots[9][i] == -1) {
			sawParent = true
		}
		if m.Plots[10][i] > 0 {
			sawPhase = true
		}
		if i > 0 {
			a, b := m.Plots[11][i], m.Plots[1][i-1]
			if !(a == b || (math.IsNaN(a) && math.IsNaN(b))) {
				t.Fatalf("bar %d d[1]=%v want %v", i, a, b)
			}
		}
	}
	if !sawReady || !sawConfirmed || !sawParent || !sawFib || !sawTarget || !sawPhase {
		t.Fatalf("missing non-trivial activations: ready=%v conf=%v parent=%v fib=%v target=%v phase=%v",
			sawReady, sawConfirmed, sawParent, sawFib, sawTarget, sawPhase)
	}
}

func TestWaveBuiltinsZeroLookaheadUnderFutureMutation(t *testing.T) {
	src := `//@version=6
indicator("Wave Causality Check")
plot(wave.ready() ? 1 : 0, "r")
plot(nz(wave.direction(), 0), "d")
plot(wave.confirmed() ? 1 : 0, "c")
plot(nz(wave.invalidation(), 0), "inv")
plot(nz(wave.target(1), 0), "t1")
plot(nz(wave.fib(0.618), 0), "f618")
plot(nz(wave.parent_direction(), 0), "pdir")
`
	base := waveZigZagBars(240)
	cut := 180
	env := Env{Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", LastClosed: true, DayOf: func(t int64) int64 { return (t / 86_400_000) * 86_400_000 }}

	prefix := slices.Clone(base[:cut])
	mPrefix := runWavePine(t, src, prefix, env)

	mutated := slices.Clone(base)
	for i := cut; i < len(mutated); i++ {
		mutated[i].H *= 3.0
		mutated[i].L *= 0.25
		mutated[i].C *= 0.4
	}
	mMutated := runWavePine(t, src, mutated, env)

	for p := range mPrefix.Plots {
		for i := range prefix {
			if mPrefix.Plots[p][i] != mMutated.Plots[p][i] {
				t.Fatalf("lookahead leak on plot %d bar %d: prefix=%v mutated=%v",
					p, i, mPrefix.Plots[p][i], mMutated.Plots[p][i])
			}
		}
	}
}

func TestPineWaveAutoScaleZeroLookahead(t *testing.T) {
	cfg := wave.DefaultConfig()
	cfg.ScaleMode = wave.ScaleAuto
	env := Env{Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", LastClosed: true, WaveConfig: &cfg}
	src := `//@version=6
indicator("Auto scale causality")
plot(wave.direction(), "direction")
plot(wave.invalidation(), "inv")
`
	bars := waveZigZagBars(150)
	for i := 100; i < len(bars); i++ {
		bars[i].L *= 0.01
	}
	full := runWavePine(t, src, bars, env)
	cut := 99
	prefix := runWavePine(t, src, bars[:cut+1], env)
	for i := 0; i <= cut; i++ {
		if full.wave.states[i] != prefix.wave.states[i] {
			t.Fatalf("Pine Auto state at %d changed when future threshold-crossing bars were present", i)
		}
		for p := range prefix.Plots {
			gotFull := full.Plots[p][i]
			gotPrefix := prefix.Plots[p][i]
			if (gotFull != gotPrefix) && !(math.IsNaN(gotFull) && math.IsNaN(gotPrefix)) {
				t.Fatalf("Pine Auto plot %d bar %d diverged: full=%v prefix=%v", p, i, gotFull, gotPrefix)
			}
		}
	}
	if full.wave.states[cut].EffectiveScale != wave.ScaleLinear {
		t.Fatalf("Pine historical state used future scale: %+v", full.wave.states[cut])
	}
	if full.wave.states[100].EffectiveScale != wave.ScaleLog || !full.wave.states[100].ScaleTransition {
		t.Fatalf("Pine post-crossing state did not transition to log: %+v", full.wave.states[100])
	}
}

func TestWaveBuiltinsIncrementalMatchesFull(t *testing.T) {
	src := `//@version=6
indicator("Wave Incremental Parity")
plot(wave.ready() ? 1 : 0, "r")
plot(wave.direction(), "d")
plot(wave.confirmed() ? 1 : 0, "c")
plot(wave.invalidation(), "inv")
plot(wave.target(1), "t1")
plot(wave.fib(0.618), "f618")
plot(wave.parent_direction(), "pdir")
plot(wave.direction()[1], "d1")
`
	checkIncremental(t, "wave-builtins", src)
}

func TestWaveBuiltinsConfigAndExamples(t *testing.T) {
	src := `//@version=6
indicator("Wave Config Test")
plot(wave.ready() ? 1 : 0, "r")
plot(nz(wave.invalidation(), -1), "inv")
`
	bars := waveZigZagBars(220)
	stdCfg := wave.ConfigForPreset(wave.PresetStandard)
	macroCfg := wave.ConfigForPreset(wave.PresetMacro)
	envStd := Env{Ticker: "SPY", IntervalMs: 3_600_000, Period: "60", LastClosed: true, WaveConfig: &stdCfg}
	envMacro := Env{Ticker: "SPY", IntervalMs: 3_600_000, Period: "60", LastClosed: true, WaveConfig: &macroCfg}
	mStd := runWavePine(t, src, bars, envStd)
	mMacro := runWavePine(t, src, bars, envMacro)

	differs := false
	for i := range bars {
		if mStd.Plots[1][i] != mMacro.Plots[1][i] {
			differs = true
			break
		}
	}
	if !differs {
		t.Fatal("expected WaveConfig preset change (Standard vs Macro) to affect wave builtin output")
	}

	examples, err := filepath.Glob("../../docs/elliott-wave/examples/*.pine")
	if err != nil {
		t.Fatal(err)
	}
	if len(examples) != 5 {
		t.Fatalf("expected 5 wave pine example scripts, got %d", len(examples))
	}
	for _, ex := range examples {
		raw, err := os.ReadFile(ex)
		if err != nil {
			t.Fatal(err)
		}
		sc, err := Compile(string(raw))
		if err != nil {
			t.Fatalf("%s compile failed: %v", ex, err)
		}
		if len(sc.Warnings) > 0 {
			t.Fatalf("%s unexpected warnings: %v", ex, sc.Warnings)
		}
		m := sc.Run(nil, bars, nil, 0, envStd)
		if m.Err != nil {
			t.Fatalf("%s runtime error: %v", ex, m.Err)
		}
	}
}

func TestPineWaveUnclosedHTFBarDuringLTFStrategy(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// Construct US regular 1H bars over two days. On day 2 morning (10:30-11:30),
	// the daily parent bar (closing at 16:00 ET) is still unclosed and must NOT leak.
	var bars []market.Bar
	days := []time.Time{
		time.Date(2024, 6, 3, 9, 30, 0, 0, ny),
		time.Date(2024, 6, 4, 9, 30, 0, 0, ny),
	}
	for dIdx, d0 := range days {
		for h := 0; h < 7; h++ {
			t0 := d0.Add(time.Duration(h) * time.Hour)
			price := 100.0 + float64(dIdx*10+h)
			if dIdx == 1 && h >= 2 {
				price = 999.0 // later day-2 spike after morning bars
			}
			bars = append(bars, market.Bar{
				T: t0.UnixMilli(),
				O: price, H: price + 1, L: price - 1, C: price + 0.5, V: 100,
			})
		}
	}

	env := Env{
		Ticker:     "US:AAPL",
		Calendar:   "XNYS",
		Session:    "rth",
		IntervalMs: 3_600_000,
		Period:     "60",
		LastClosed: true,
		Loc:        ny,
	}
	src := `//@version=6
indicator("HTF Causality")
plot(wave.parent_direction(), "pdir")
plot(wave.direction(), "dir")
`
	full := runWavePine(t, src, bars, env)
	// Cut right after day 2 morning 10:30 bar (index 8, close = 11:30 ET < 16:00 ET).
	cut := 8
	prefix := runWavePine(t, src, bars[:cut+1], env)
	for i := 0; i <= cut; i++ {
		if full.wave.states[i] != prefix.wave.states[i] {
			t.Fatalf("bar %d wave state leaked future HTF/LTF info: full=%+v prefix=%+v", i, full.wave.states[i], prefix.wave.states[i])
		}
	}
}

func TestPineScriptUsesWaveFlag(t *testing.T) {
	wSc, err := Compile("//@version=6\nindicator(\"w\")\nplot(wave.direction())")
	if err != nil {
		t.Fatal(err)
	}
	if !wSc.UsesWave {
		t.Fatal("expected UsesWave=true for wave.direction script")
	}
	plainSc, err := Compile("//@version=6\nindicator(\"p\")\nplot(ta.sma(close, 5))")
	if err != nil {
		t.Fatal(err)
	}
	if plainSc.UsesWave {
		t.Fatal("expected UsesWave=false for script without wave builtins")
	}
}

func TestPineWaveFibLogCustomRatios(t *testing.T) {
	bars := waveZigZagBars(5)
	states := make([]wave.BarWaveState, len(bars))
	times := make([]int64, len(bars))
	fibStart, fibEnd := 100.0, 1000.0
	ruler := wave.BuildRulerWithScale(
		wave.FibPoint{Time: "2025-01-01", Price: fibStart},
		wave.FibPoint{Time: "2025-01-02", Price: fibEnd},
		500, "confirmed_swing", true, "2025-01-02",
		[]float64{0.382, 0.55, 0.618}, []float64{1.618, 2.0}, true,
	)
	if ruler == nil {
		t.Fatal("expected non-nil log FibRuler")
	}
	for i, b := range bars {
		times[i] = b.T
		states[i] = wave.BarWaveState{
			Ready:          true,
			HasFib:         true,
			FibStart:       fibStart,
			FibEnd:         fibEnd,
			Fib382:         ruler.Levels[0].Price,
			Fib618:         ruler.Levels[2].Price,
			Fib1618:        ruler.Levels[3].Price,
			EffectiveScale: wave.ScaleLog,
			Status:         "active",
		}
	}
	src := `//@version=6
indicator("Log Fib Custom Ratios")
plot(wave.fib(0.55), "r055")
plot(wave.fib(2.0), "r200")
`
	m := runWavePine(t, src, bars, Env{
		Ticker: "BTCUSDT", IntervalMs: 3_600_000, Period: "60", WaveMode: "full",
		WaveStates: states, WaveStateTimes: times,
	})
	want055 := ruler.Levels[1].Price // 10^(3 - 2*0.55) = 10^1.9
	want200 := ruler.Levels[4].Price // 10^(1 + 2*2.0) = 10^5
	got055 := m.Plots[0][len(bars)-1]
	got200 := m.Plots[1][len(bars)-1]
	if math.Abs(got055-want055) > 1e-6 || math.Abs(got200-want200) > 1e-6 {
		t.Fatalf("log custom wave.fib = (%.6f, %.6f), want (%.6f, %.6f)", got055, got200, want055, want200)
	}
}
