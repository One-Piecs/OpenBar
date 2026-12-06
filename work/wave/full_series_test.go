package wave

import (
	"errors"
	"math"
	"testing"
	"time"
)

func almostEqualFloat(a, b, tol float64) bool {
	if math.IsNaN(a) && math.IsNaN(b) {
		return true
	}
	return math.Abs(a-b) <= tol*max(1.0, max(math.Abs(a), math.Abs(b)))
}

func assertStatesMatch(t *testing.T, idx int, got, want BarWaveState) {
	t.Helper()
	if got.Ready != want.Ready ||
		got.Direction != want.Direction ||
		got.Phase != want.Phase ||
		got.Confirmed != want.Confirmed ||
		got.HasInvalidation != want.HasInvalidation ||
		!almostEqualFloat(got.Invalidation, want.Invalidation, 1e-6) ||
		got.HasTarget1 != want.HasTarget1 ||
		!almostEqualFloat(got.Target1, want.Target1, 1e-6) ||
		got.HasTarget2 != want.HasTarget2 ||
		!almostEqualFloat(got.Target2, want.Target2, 1e-6) ||
		got.HasTarget3 != want.HasTarget3 ||
		!almostEqualFloat(got.Target3, want.Target3, 1e-6) ||
		got.HasFib != want.HasFib ||
		!almostEqualFloat(got.FibStart, want.FibStart, 1e-6) ||
		!almostEqualFloat(got.FibEnd, want.FibEnd, 1e-6) ||
		!almostEqualFloat(got.Fib618, want.Fib618, 1e-6) ||
		!almostEqualFloat(got.Fib1618, want.Fib1618, 1e-6) ||
		got.HasParentDir != want.HasParentDir ||
		got.ParentDirection != want.ParentDirection ||
		got.Status != want.Status ||
		got.EffectiveScale != want.EffectiveScale {
		t.Fatalf("bar %d state mismatch:\n got = %+v\nwant = %+v", idx, got, want)
	}
}

func TestEvaluateFullSeriesExactHistoricalParityDailyAndHourly(t *testing.T) {
	cfg := DefaultConfig()
	daily := genBenchRawBars(160, 86_400_000, false)
	obs := time.UnixMilli(daily[len(daily)-1].CloseTime).Add(time.Hour)

	states, err := EvaluateFullSeries(FullSeriesInput{
		Symbol:     "US:SPY",
		Calendar:   "XNYS",
		Degree:     Degree1D,
		Daily:      daily,
		ChartBars:  daily,
		ObservedAt: obs,
		LastClosed: true,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != len(daily) {
		t.Fatalf("len(states)=%d want %d", len(states), len(daily))
	}

	// Verify exact historical parity against standalone Analyze at EVERY bar k >= 20!
	for k := 20; k < len(daily); k++ {
		cutoff := time.UnixMilli(daily[k].CloseTime).UTC()
		res, err := Analyze(AnalysisInput{
			Symbol:     "US:SPY",
			Calendar:   "XNYS",
			ObservedAt: obs,
			AsOf:       cutoff,
			Daily:      daily,
		}, cfg)
		if err != nil {
			t.Fatalf("Analyze cutoff %d: %v", k, err)
		}
		want := ProjectBarWaveState(res, Degree1D, daily[k].Close, states[k].PivotConfirmed)
		assertStatesMatch(t, k, states[k], want)
	}

	// Future mutation invariance strictly past cutoff.
	cut := 110
	mutDaily := append([]RawBar(nil), daily...)
	for j := cut + 1; j < len(mutDaily); j++ {
		mutDaily[j].High *= 3
		mutDaily[j].Low *= 0.2
		mutDaily[j].Close *= 2
	}
	mutStates, err := EvaluateFullSeries(FullSeriesInput{
		Symbol:     "US:SPY",
		Calendar:   "XNYS",
		Degree:     Degree1D,
		Daily:      mutDaily,
		ChartBars:  mutDaily,
		ObservedAt: obs,
		LastClosed: true,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for k := 0; k <= cut; k++ {
		assertStatesMatch(t, k, mutStates[k], states[k])
	}

	// Hourly multi-timeframe test (ETH/crypto 24/7).
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	var cryptoDaily []RawBar
	for d := 0; d < 120; d++ {
		t0 := base.AddDate(0, 0, d)
		c := 100 + float64(d%17)*1.2 - float64(d%5)*0.4
		cryptoDaily = append(cryptoDaily, RawBar{
			Time: t0.UnixMilli(), CloseTime: t0.Add(24 * time.Hour).UnixMilli(),
			Open: c - 0.5, High: c + 1.5, Low: c - 1.5, Close: c, Volume: 500,
		})
	}
	var cryptoHourly []RawBar
	hBase := base.AddDate(0, 0, 105)
	for h := 0; h < 120; h++ {
		t0 := hBase.Add(time.Duration(h) * time.Hour)
		waveMod := float64(h%16) * 0.6
		if h%16 >= 10 {
			waveMod = float64(16-h%16) * 0.5
		}
		c := 110 + waveMod
		cryptoHourly = append(cryptoHourly, RawBar{
			Time: t0.UnixMilli(), CloseTime: t0.Add(time.Hour).UnixMilli(),
			Open: c - 0.3, High: c + 0.6, Low: c - 0.6, Close: c, Volume: 100,
		})
	}
	hObs := time.UnixMilli(cryptoHourly[len(cryptoHourly)-1].CloseTime).Add(time.Hour)
	hStates, err := EvaluateFullSeries(FullSeriesInput{
		Symbol:         "BTCUSDT",
		Calendar:       "24/7",
		Degree:         Degree1H,
		Daily:          cryptoDaily,
		Hourly:         cryptoHourly,
		ChartBars:      cryptoHourly,
		ObservedAt:     hObs,
		ExtendedHourly: true,
		LastClosed:     true,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for k := 20; k < len(cryptoHourly); k++ {
		cutoff := time.UnixMilli(cryptoHourly[k].CloseTime).UTC()
		res, err := Analyze(AnalysisInput{
			Symbol:         "BTCUSDT",
			Calendar:       "24/7",
			ExtendedHourly: true,
			ObservedAt:     hObs,
			AsOf:           cutoff,
			Daily:          cryptoDaily,
			Hourly:         cryptoHourly,
		}, cfg)
		if err != nil {
			t.Fatalf("Hourly Analyze cutoff %d: %v", k, err)
		}
		want := ProjectBarWaveState(res, Degree1H, cryptoHourly[k].Close, hStates[k].PivotConfirmed)
		assertStatesMatch(t, k, hStates[k], want)
	}
}

func TestWaveInvalidationLifecycle(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinGap = 4
	bars := genBenchRawBars(120, 3_600_000, true)
	baseStates := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "", true)
	// Find a pivot-confirmed active upward bar so MinGap=4 prevents an immediate recount on activeIdx+1/+2.
	activeIdx := -1
	for i := 30; i < len(bars)-20; i++ {
		st := baseStates[i]
		if st.PivotConfirmed && st.Ready && st.Confirmed && st.Direction > 0 && st.HasInvalidation && st.HasTarget1 {
			activeIdx = i
			break
		}
	}
	if activeIdx < 0 {
		t.Fatal("failed to locate pivot-confirmed active upward wave in fixture")
	}

	invPrice := baseStates[activeIdx].Invalidation
	modBars := append([]RawBar(nil), bars[:activeIdx+1]...)
	prev := bars[activeIdx]
	stepMs := int64(3_600_000)
	mkBar := func(idx int, o, h, l, c float64) RawBar {
		tm := prev.Time + int64(idx)*stepMs
		return RawBar{Time: tm, CloseTime: tm + stepMs, Open: o, High: h, Low: l, Close: c, Volume: 100}
	}
	// Bar +1 breaches invalidation downwards without confirming a pivot.
	modBars = append(modBars, mkBar(1, prev.Close, prev.High, invPrice*0.99, invPrice*0.995))
	// Bar +2 recovers above invalidation without confirming a pivot -> must stay invalidated!
	modBars = append(modBars, mkBar(2, invPrice*1.005, prev.High, invPrice*1.002, prev.Close))
	// Bars +3..+12 carve a clear downward reversal move past MinGap so a new pivot confirms and recounts.
	cur := prev.Close
	for k := 3; k <= 12; k++ {
		next := cur - 4.0
		modBars = append(modBars, mkBar(k, cur, cur+0.2, next-0.2, next))
		cur = next
	}

	states := EvaluateSeries(modBars, nil, cfg, Degree1H, "BTCUSDT", "", true)
	i1 := activeIdx + 1
	i2 := activeIdx + 2
	if states[i1].Status != "invalidated" || states[i1].Confirmed || states[i1].HasTarget1 || states[i1].HasTarget2 || states[i1].HasTarget3 {
		t.Fatalf("breach bar should invalidate and suppress targets: %+v", states[i1])
	}
	if states[i2].PivotConfirmed {
		t.Fatalf("bounce bar unexpectedly confirmed a pivot within MinGap=%d: %+v", cfg.MinGap, states[i2])
	}
	if states[i2].Status != "invalidated" || states[i2].Confirmed || states[i2].HasTarget1 || states[i2].HasTarget2 || states[i2].HasTarget3 {
		t.Fatalf("bounce without recount erroneously recovered from invalidated: %+v", states[i2])
	}
	recounted := false
	for k := i2 + 1; k < len(states); k++ {
		if states[k].PivotConfirmed && states[k].Status != "invalidated" && states[k].Ready {
			recounted = true
			break
		}
	}
	if !recounted {
		t.Fatalf("expected subsequent confirmed pivot recount to recover cleanly from invalidated")
	}
}

func TestProjectBarWaveStateSuppressesTargetsOnInvalidatedAndConflict(t *testing.T) {
	res := AnalysisResult{
		ScaleUsed: ScaleLinear,
		Order:     []Degree{Degree1W, Degree1D},
		Levels: map[Degree]*LevelResult{
			Degree1W: {
				Level:  Degree1W,
				Status: "invalidated",
				Active: &ActiveWave{Level: Degree1W, Direction: -1, Label: "C"},
			},
			Degree1D: {
				Level:  Degree1D,
				Status: "invalidated",
				Parent: &ParentContext{Level: Degree1W, Direction: -1},
				Active: &ActiveWave{
					Level:            Degree1D,
					Direction:        1,
					Label:            "3",
					AnchorStartPrice: 100,
					Invalidation:     Boundary{Price: 95, Breach: "below"},
				},
				Scenarios: []Scenario{
					{ID: 1, Code: "normal", Route: "follow", Visible: true, Targets: &[2]float64{120, 140}},
				},
			},
		},
	}
	st := ProjectBarWaveState(res, Degree1D, 94, false)
	if st.Status != "invalidated" || st.Confirmed || st.HasTarget1 || st.HasTarget2 || st.HasTarget3 {
		t.Fatalf("invalidated state leaked confirmed/targets: %+v", st)
	}
	if st.HasParentDir {
		t.Fatalf("invalidated parent leaked ParentDirection: %+v", st)
	}
}

func TestEvaluateFullSeriesErrorsFailClosed(t *testing.T) {
	daily := genBenchRawBars(40, 86_400_000, false)
	_, err := EvaluateFullSeries(FullSeriesInput{
		Symbol: "TSE:7203", Daily: daily, ChartBars: daily, LastClosed: true,
	}, DefaultConfig())
	if !errors.Is(err, ErrUnsupportedCalendar) {
		t.Fatalf("expected ErrUnsupportedCalendar, got %v", err)
	}

	_, err = EvaluateFullSeries(FullSeriesInput{
		Symbol: "US:SPY", Calendar: "XNYS", ChartBars: daily, LastClosed: true,
	}, DefaultConfig())
	if !errors.Is(err, ErrNoDailyBars) {
		t.Fatalf("expected ErrNoDailyBars, got %v", err)
	}
}

func BenchmarkEvaluateFullSeries500(b *testing.B) {
	cfg := DefaultConfig()
	daily := genBenchRawBars(500, 86_400_000, false)
	obs := time.UnixMilli(daily[len(daily)-1].CloseTime).Add(time.Hour)
	b.Run("Daily_500", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			st, err := EvaluateFullSeries(FullSeriesInput{
				Symbol: "US:SPY", Calendar: "XNYS", Degree: Degree1D,
				Daily: daily, ChartBars: daily, ObservedAt: obs, LastClosed: true,
			}, cfg)
			if err != nil || len(st) != 500 {
				b.Fatalf("err=%v len=%d", err, len(st))
			}
		}
	})
}
