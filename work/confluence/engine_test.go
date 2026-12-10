package confluence

import (
	"testing"
	"time"

	"candle/chanlun"
	"candle/market"
	"candle/wave"
)

func makeConfluenceBars(n int, up bool) []market.Bar {
	out := make([]market.Bar, n)
	baseT := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	price := 100.0
	if !up {
		price = 220.0
	}
	for i := range n {
		step := 1.4
		if i%12 >= 8 {
			step = -0.6
		}
		if !up {
			step = -step
		}
		o := price
		c := max(10.0, o+step)
		out[i] = market.Bar{
			T: baseT + int64(i)*86_400_000,
			O: o,
			H: max(o, c) + 0.8,
			L: min(o, c) - 0.8,
			C: c,
			V: 1500 + float64(i%5)*200,
		}
		price = c
	}
	return out
}

func makeSyntheticWaveResult(deg wave.Degree, status string, dir int, label string, inv float64, parentDir int, fib *wave.FibRuler) wave.AnalysisResult {
	row := &wave.LevelResult{
		Level:      deg,
		Status:     status,
		ClosedBars: 120,
		Active: &wave.ActiveWave{
			Level:            deg,
			Label:            label,
			Direction:        dir,
			AnchorStartTime:  "2025-02-01",
			AnchorStartPrice: 110,
			AvailableSince:   "2025-02-05",
			Invalidation:     wave.Boundary{Price: inv, Level: deg, EffectiveFrom: "2025-02-01"},
		},
		Fibonacci: fib,
	}
	if parentDir != 0 {
		row.Parent = &wave.ParentContext{
			Level:             wave.Degree1W,
			Direction:         parentDir,
			AnchorStartTime:   "2025-01-10",
			AnchorStartPrice:  95,
			AvailableSince:    "2025-01-17",
			ExpectedStructure: wave.ImpulseLabels,
		}
	}
	if status == "invalidated" {
		row.Breach = &wave.BreachInfo{
			Boundary: wave.Boundary{Price: inv, Level: deg},
			Date:     "2025-03-01",
		}
	}
	return wave.AnalysisResult{
		HighestLevel: deg,
		Order:        []wave.Degree{deg},
		Levels:       map[wave.Degree]*wave.LevelResult{deg: row},
	}
}

func makeSyntheticChanSeries(dir int, longBias int, zoneState int, segFactor int, penState int, macdDir int, zoneLow, zoneHigh float64) *ChanInput {
	return &ChanInput{
		Chart: chanlun.Chart{
			SegmentZones: []chanlun.Zone{{Low: zoneLow, High: zoneHigh, First: 10, Last: 50}},
		},
		Bias: chanlun.Bias{
			Long: longBias, State: [3]int{zoneState, penState, macdDir},
			Factors: [4]int{zoneState * 18, segFactor * 12, penState * 7, macdDir * 6},
			Samples: 80,
		},
		Evidence: chanlun.Evidence{MACDReady: true, MACDDirection: macdDir, PriceDirection: dir},
	}
}

func evaluateChanWaveConfluence(bars []market.Bar, symbol, interval string, ch *ChanInput, w *wave.AnalysisResult, degree wave.Degree, weights *Weights) Result {
	return Evaluate(bars, symbol, interval, ch, w, degree, weights, func(t int64, interval string) int64 {
		if interval == "1d" { return t + 86_400_000 }
		return t
	})
}

func TestChanWaveConfluenceAllSixVerdictsAndStatuses(t *testing.T) {
	bullBars := makeConfluenceBars(80, true)
	bearBars := makeConfluenceBars(80, false)
	bullFib := &wave.FibRuler{Direction: 1, Position: wave.FibPosition{State: "above"}, AvailableSince: "2025-02-10"}
	bearFib := &wave.FibRuler{Direction: -1, Position: wave.FibPosition{State: "below"}, AvailableSince: "2025-02-10"}

	t.Run("strong_bull_confluence", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
		ch := makeSyntheticChanSeries(1, 82, 1, 1, 1, 1, 105, 115)
		got := evaluateChanWaveConfluence(bullBars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Status != "ready" || got.Verdict != VerdictStrongBull || got.Direction != 1 || got.Score < 55 {
			t.Fatalf("unexpected strong bull confluence: %+v", got)
		}
		if got.AgreementRatio < 0.8 || !got.HasWaveDefense || !got.HasChanZone {
			t.Fatalf("expected high agreement and levels, got %+v", got)
		}
	})

	t.Run("moderate_bull_confluence", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "provisional", 1, "2", 102, 1, bullFib)
		ch := makeSyntheticChanSeries(0, 52, 0, 0, 1, 0, 110, 130)
		got := evaluateChanWaveConfluence(bullBars[:20], "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Status != "ready" || got.Verdict != VerdictModerateBull || got.Direction != 1 {
			t.Fatalf("unexpected moderate bull confluence: %+v", got)
		}
	})

	t.Run("neutral_wait", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "provisional", 1, "2", 102, 0, nil)
		ch := makeSyntheticChanSeries(0, 50, 0, -1, 0, -1, 110, 130)
		got := evaluateChanWaveConfluence(bullBars[:20], "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Verdict != VerdictNeutralWait {
			t.Fatalf("expected neutral_wait, got %+v", got)
		}
	})

	t.Run("structure_conflict_opposing_directions", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
		ch := makeSyntheticChanSeries(-1, 22, -1, -1, -1, -1, 140, 155)
		got := evaluateChanWaveConfluence(bearBars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Verdict != VerdictConflict || got.Direction != 0 {
			t.Fatalf("expected structure_conflict, got %+v", got)
		}
	})

	t.Run("structure_conflict_wave_invalidated", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "invalidated", 1, "3", 102, 1, bullFib)
		ch := makeSyntheticChanSeries(1, 74, 1, 1, 1, 1, 105, 115)
		got := evaluateChanWaveConfluence(bullBars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Verdict != VerdictConflict {
			t.Fatalf("invalidated wave must force structure_conflict, got %+v", got)
		}
	})

	t.Run("moderate_bear_confluence", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "provisional", -1, "B", 215, -1, bearFib)
		ch := makeSyntheticChanSeries(0, 48, 0, 0, -1, 0, 180, 200)
		got := evaluateChanWaveConfluence(bearBars[:20], "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Status != "ready" || got.Verdict != VerdictModerateBear || got.Direction != -1 {
			t.Fatalf("unexpected moderate bear confluence: %+v", got)
		}
	})

	t.Run("strong_bear_confluence", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "active", -1, "3", 215, -1, bearFib)
		ch := makeSyntheticChanSeries(-1, 18, -1, -1, -1, -1, 190, 205)
		got := evaluateChanWaveConfluence(bearBars, "US:AAPL", "1d", ch, &w, wave.Degree1D, nil)
		if got.Status != "ready" || got.Verdict != VerdictStrongBear || got.Direction != -1 || got.Score > -55 {
			t.Fatalf("unexpected strong bear confluence: %+v", got)
		}
	})

	t.Run("single_engine_and_insufficient", func(t *testing.T) {
		w := makeSyntheticWaveResult(wave.Degree1D, "active", 1, "3", 102, 1, bullFib)
		waveOnly := evaluateChanWaveConfluence(bullBars, "US:AAPL", "1d", nil, &w, wave.Degree1D, nil)
		if waveOnly.Status != "wave_only" || waveOnly.Verdict == VerdictStrongBull {
			t.Fatalf("expected wave_only without strong dual verdict, got %+v", waveOnly)
		}
		ch := makeSyntheticChanSeries(1, 75, 1, 1, 1, 1, 105, 115)
		chanOnly := evaluateChanWaveConfluence(bullBars, "US:AAPL", "1d", ch, nil, wave.Degree1D, nil)
		if chanOnly.Status != "chan_only" {
			t.Fatalf("expected chan_only, got %+v", chanOnly)
		}
		insuff := evaluateChanWaveConfluence(bullBars[:5], "US:AAPL", "1d", nil, nil, wave.Degree1D, nil)
		if insuff.Status != "insufficient" || insuff.Verdict != VerdictNeutralWait {
			t.Fatalf("expected insufficient/neutral_wait, got %+v", insuff)
		}
	})
}

