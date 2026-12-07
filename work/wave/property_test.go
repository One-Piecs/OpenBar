package wave

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

func genSeededDailyBars(seed uint64, n int, drift, vol float64) []RawBar {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	out := make([]RawBar, 0, n)
	t := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	price := 100.0
	for len(out) < n {
		for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
			t = t.AddDate(0, 0, 1)
		}
		step := drift + (rng.Float64()-0.5)*vol
		o := price
		c := math.Max(1.0, o*(1+step))
		hi := math.Max(o, c) * (1 + rng.Float64()*vol*0.35)
		lo := math.Max(0.5, math.Min(o, c)*(1-rng.Float64()*vol*0.35))
		ms := t.UnixMilli()
		out = append(out, RawBar{
			Time:      ms,
			CloseTime: ms + 86_400_000,
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    1000 + float64(rng.IntN(5000)),
			Source:    "prop",
		})
		price = c
		t = t.AddDate(0, 0, 1)
	}
	return out
}

func scaleRawBars(bars []RawBar, k float64) []RawBar {
	out := make([]RawBar, len(bars))
	for i, b := range bars {
		b.Open *= k
		b.High *= k
		b.Low *= k
		b.Close *= k
		out[i] = b
	}
	return out
}

func TestPropertyPrefixInvariance(t *testing.T) {
	modes := []ScaleMode{ScaleLinear, ScaleLog, ScaleAuto}
	for seed := uint64(1); seed <= 6; seed++ {
		bars := genSeededDailyBars(seed, 90, 0.004, 0.04)
		split := 65
		asOf := time.UnixMilli(bars[split-1].CloseTime)
		obs := time.UnixMilli(bars[len(bars)-1].CloseTime)
		for _, mode := range modes {
			cfg := DefaultConfig()
			cfg.ScaleMode = mode
			prefixOnly, err := Analyze(AnalysisInput{
				Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: asOf, AsOf: asOf, Daily: bars[:split],
			}, cfg)
			if err != nil {
				t.Fatalf("seed=%d mode=%s prefix error: %v", seed, mode, err)
			}
			withFuture, err := Analyze(AnalysisInput{
				Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: asOf, Daily: bars,
			}, cfg)
			if err != nil {
				t.Fatalf("seed=%d mode=%s future error: %v", seed, mode, err)
			}
			if prefixOnly.Chain != withFuture.Chain || prefixOnly.ScaleUsed != withFuture.ScaleUsed {
				t.Fatalf("seed=%d mode=%s prefix invariance broken: (%q,%s) vs (%q,%s)",
					seed, mode, prefixOnly.Chain, prefixOnly.ScaleUsed, withFuture.Chain, withFuture.ScaleUsed)
			}

			s1 := EvaluateSeries(bars[:split], nil, cfg, Degree1D, "BTCUSDT", "", true)
			s2 := EvaluateSeries(bars, nil, cfg, Degree1D, "BTCUSDT", "", true)
			if s1[split-1] != s2[split-1] {
				t.Fatalf("seed=%d mode=%s EvaluateSeries prefix invariance broken at bar %d", seed, mode, split-1)
			}

			fs1, err := EvaluateFullSeries(FullSeriesInput{
				Symbol: "BTCUSDT", Calendar: "24/7", Degree: Degree1D,
				Daily: bars[:split], ChartBars: bars[:split], ObservedAt: asOf, LastClosed: true,
			}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			fs2, err := EvaluateFullSeries(FullSeriesInput{
				Symbol: "BTCUSDT", Calendar: "24/7", Degree: Degree1D,
				Daily: bars, ChartBars: bars, ObservedAt: obs, LastClosed: true,
			}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if fs1[split-1] != fs2[split-1] {
				t.Fatalf("seed=%d mode=%s EvaluateFullSeries prefix invariance broken", seed, mode)
			}
		}
	}
}

func TestPropertyFutureMutationInvariance(t *testing.T) {
	for seed := uint64(10); seed <= 16; seed++ {
		bars := genSeededDailyBars(seed, 90, 0.005, 0.04)
		cutoff := 55
		asOf := time.UnixMilli(bars[cutoff-1].CloseTime)
		endObs := time.UnixMilli(bars[len(bars)-1].CloseTime)
		cfg := DefaultConfig()
		cfg.ScaleMode = ScaleAuto

		// 1. Historical replay: mutating any bar >= cutoff (CloseTime > asOf) cannot alter AsOf state.
		mutReplay := append([]RawBar(nil), bars...)
		for i := cutoff; i < len(mutReplay); i++ {
			mutReplay[i].Open *= 12
			mutReplay[i].High *= 18
			mutReplay[i].Low *= 0.1
			mutReplay[i].Close *= 15
		}
		resA, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: endObs, AsOf: asOf, Daily: bars}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		resB, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: endObs, AsOf: asOf, Daily: mutReplay}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if resA.Chain != resB.Chain || resA.ScaleUsed != resB.ScaleUsed || resA.DataRevision != resB.DataRevision {
			t.Fatalf("seed=%d replay future mutation altered AsOf=%s state: (%s,%s,%s) vs (%s,%s,%s)",
				seed, asOf.Format("2006-01-02"), resA.Chain, resA.ScaleUsed, resA.DataRevision, resB.Chain, resB.ScaleUsed, resB.DataRevision)
		}

		// 2. Live observation: mutating strictly future sessions > todayLocal cannot alter live state.
		mutLive := append([]RawBar(nil), bars...)
		for i := cutoff + 1; i < len(mutLive); i++ {
			mutLive[i].Open *= 12
			mutLive[i].High *= 18
			mutLive[i].Low *= 0.1
			mutLive[i].Close *= 15
		}
		liveA, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: asOf, AsOf: asOf, Daily: bars}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		liveB, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: asOf, AsOf: asOf, Daily: mutLive}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if liveA.Chain != liveB.Chain || liveA.ScaleUsed != liveB.ScaleUsed || liveA.DataRevision != liveB.DataRevision {
			t.Fatalf("seed=%d live future mutation altered AsOf=%s state: (%s,%s,%s) vs (%s,%s,%s)",
				seed, asOf.Format("2006-01-02"), liveA.Chain, liveA.ScaleUsed, liveA.DataRevision, liveB.Chain, liveB.ScaleUsed, liveB.DataRevision)
		}
	}
}

func TestPropertyScaleInvariance(t *testing.T) {
	// Power-of-two constants are exact in IEEE-754 float64, isolating pure scale invariance from mantissa rounding.
	factors := []float64{0.125, 8.0, 1024.0}
	for _, mode := range []ScaleMode{ScaleLinear, ScaleLog} {
		cfg := DefaultConfig()
		cfg.ScaleMode = mode
		for seed := uint64(20); seed <= 25; seed++ {
			baseBars := genSeededDailyBars(seed, 95, 0.002, 0.035)
			obs := time.UnixMilli(baseBars[len(baseBars)-1].CloseTime)
			baseRes, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: baseBars}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range factors {
				scaledBars := scaleRawBars(baseBars, k)
				scaledRes, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: scaledBars}, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if baseRes.HighestLevel != scaledRes.HighestLevel {
					t.Fatalf("seed=%d mode=%s k=%g highest level mismatch: %s vs %s",
						seed, mode, k, baseRes.HighestLevel, scaledRes.HighestLevel)
				}
				b1D, s1D := baseRes.Levels[Degree1D], scaledRes.Levels[Degree1D]
				if b1D != nil && s1D != nil {
					if b1D.Status != s1D.Status || b1D.PivotCount != s1D.PivotCount {
						t.Fatalf("seed=%d mode=%s k=%g 1D count/status mismatch: (%s,%d) vs (%s,%d)",
							seed, mode, k, b1D.Status, b1D.PivotCount, s1D.Status, s1D.PivotCount)
					}
					for i := range b1D.Pivots {
						if b1D.Pivots[i].Time != s1D.Pivots[i].Time || b1D.Pivots[i].Kind != s1D.Pivots[i].Kind {
							t.Fatalf("seed=%d mode=%s k=%g pivot[%d] time/kind shifted", seed, mode, k, i)
						}
						if rel := math.Abs(s1D.Pivots[i].Price-b1D.Pivots[i].Price*k) / (b1D.Pivots[i].Price * k); rel > 1e-6 {
							t.Fatalf("seed=%d mode=%s k=%g pivot[%d] price failed scaling: got=%g want=%g",
								seed, mode, k, i, s1D.Pivots[i].Price, b1D.Pivots[i].Price*k)
						}
					}
				}
			}
		}
	}
}

func TestPropertyNoInvalidGeometry(t *testing.T) {
	cfg := DefaultConfig()
	for seed := uint64(30); seed <= 39; seed++ {
		bars := genSeededDailyBars(seed, 110, 0.001, 0.045)
		obs := time.UnixMilli(bars[len(bars)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: bars}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		for deg, row := range res.Levels {
			if row == nil {
				continue
			}
			for i := 1; i < len(row.Bars); i++ {
				if row.Bars[i].Time <= row.Bars[i-1].Time {
					t.Fatalf("seed=%d %s non-increasing bar time at %d", seed, deg, i)
				}
			}
			for i, p := range row.Pivots {
				if p.Kind != 1 && p.Kind != -1 {
					t.Fatalf("seed=%d %s invalid pivot kind %d", seed, deg, p.Kind)
				}
				if p.ConfirmedTime < p.EventTime {
					t.Fatalf("seed=%d %s pivot[%d] confirmed before event: %d < %d", seed, deg, i, p.ConfirmedTime, p.EventTime)
				}
				if p.AvailableTime < p.ConfirmedTime {
					t.Fatalf("seed=%d %s pivot[%d] available before confirmed: %d < %d", seed, deg, i, p.AvailableTime, p.ConfirmedTime)
				}
				if i > 0 && p.Kind == row.Pivots[i-1].Kind {
					t.Fatalf("seed=%d %s consecutive pivots share kind %d", seed, deg, p.Kind)
				}
			}
		}
	}
}

func TestPropertyNoNaNOrInfAndPositivePrices(t *testing.T) {
	for _, mode := range []ScaleMode{ScaleLinear, ScaleLog, ScaleAuto} {
		cfg := DefaultConfig()
		cfg.ScaleMode = mode
		for seed := uint64(40); seed <= 47; seed++ {
			bars := genSeededDailyBars(seed, 120, 0.01, 0.05)
			obs := time.UnixMilli(bars[len(bars)-1].CloseTime)
			res, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: bars}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			assertFiniteResult(t, &res)
			if row := res.Levels[Degree1D]; row != nil {
				if row.Active != nil && row.Active.Invalidation.Price != 0 && res.ScaleUsed == ScaleLog && row.Active.Invalidation.Price <= 0 {
					t.Fatalf("seed=%d non-positive invalidation in Log mode: %+v", seed, row.Active.Invalidation)
				}
				if row.Fibonacci != nil && res.ScaleUsed == ScaleLog {
					for _, lv := range row.Fibonacci.Levels {
						if lv.Price <= 0 {
							t.Fatalf("seed=%d non-positive Log fib price: %+v", seed, lv)
						}
					}
				}
			}
			states := EvaluateSeries(bars, nil, cfg, Degree1D, "BTCUSDT", "", true)
			for i, st := range states {
				vals := []float64{st.Invalidation, st.Target1, st.Target2, st.Target3, st.Fib236, st.Fib382, st.Fib500, st.Fib618, st.Fib786, st.Fib1272, st.Fib1618}
				for _, v := range vals {
					if math.IsNaN(v) || math.IsInf(v, 0) {
						t.Fatalf("seed=%d mode=%s bar=%d NaN/Inf in BarWaveState: %+v", seed, mode, i, st)
					}
				}
				if mode == ScaleLog && st.HasInvalidation && st.Invalidation <= 0 {
					t.Fatalf("seed=%d bar=%d non-positive Log invalidation: %+v", seed, i, st)
				}
			}
		}
	}
}

func TestPropertyDeterministicOutput(t *testing.T) {
	cfg := DefaultConfig()
	for seed := uint64(50); seed <= 54; seed++ {
		bars := genSeededDailyBars(seed, 100, 0.003, 0.04)
		obs := time.UnixMilli(bars[len(bars)-1].CloseTime)
		r1, err := Analyze(AnalysisInput{Symbol: "US:AAPL", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: bars}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		r2, err := Analyze(AnalysisInput{Symbol: "US:AAPL", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: bars}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		b1, err := json.Marshal(r1)
		if err != nil {
			t.Fatal(err)
		}
		b2, err := json.Marshal(r2)
		if err != nil {
			t.Fatal(err)
		}
		if string(b1) != string(b2) {
			t.Fatalf("seed=%d non-deterministic JSON output", seed)
		}
	}
}

func TestPropertyNormalizeBarsPermutationInvarianceAndReplayEquivalence(t *testing.T) {
	cfg := DefaultConfig()
	for seed := uint64(60); seed <= 64; seed++ {
		bars := genSeededDailyBars(seed, 80, 0.005, 0.035)
		normBase, qBase := NormalizeBars(bars, false, time.UTC)

		shuffled := append([]RawBar(nil), bars...)
		rng := rand.New(rand.NewPCG(seed+999, seed+1001))
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		normShuf, qShuf := NormalizeBars(shuffled, false, time.UTC)

		b1, _ := json.Marshal(normBase)
		b2, _ := json.Marshal(normShuf)
		if string(b1) != string(b2) || qBase.InvalidDropped != qShuf.InvalidDropped || qBase.DuplicateDropped != qShuf.DuplicateDropped {
			t.Fatalf("seed=%d NormalizeBars permutation invariance failed", seed)
		}

		// Replay equivalence: stepping Analyze(AsOf) bar-by-bar equals EvaluateFullSeries.
		obs := time.UnixMilli(bars[len(bars)-1].CloseTime)
		fullStates, err := EvaluateFullSeries(FullSeriesInput{
			Symbol: "BTCUSDT", Calendar: "24/7", Degree: Degree1D,
			Daily: bars, ChartBars: bars, ObservedAt: obs, LastClosed: true,
		}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, idx := range []int{25, 45, 79} {
			stepObs := time.UnixMilli(bars[idx].CloseTime)
			stepRes, err := Analyze(AnalysisInput{
				Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: stepObs, AsOf: stepObs, Daily: bars[:idx+1],
			}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := ProjectBarWaveState(stepRes, Degree1D, bars[idx].Close, fullStates[idx].PivotConfirmed)
			if got != fullStates[idx] {
				t.Fatalf("seed=%d idx=%d replay != EvaluateFullSeries: got=%+v want=%+v", seed, idx, got, fullStates[idx])
			}
		}
	}
}
