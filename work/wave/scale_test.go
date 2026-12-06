package wave

import (
	"math"
	"testing"
	"time"
)

func downWave5Count() Count {
	// Down impulse where W1 is huge (10000 -> 100) and W3 is short (500 -> 60):
	// the linear W5 cap would be 100 - 440 = -340.
	prices := []float64{10000, 100, 500, 60, 100}
	pts := make([]Pivot, len(prices))
	for i, p := range prices {
		kind := 1
		if i%2 == 1 {
			kind = -1
		}
		pts[i] = Pivot{Time: string(rune('a' + i)), Price: p, Kind: kind}
	}
	return Count{Labels: ImpulseLabels, Points: pts, Direction: -1}
}

func TestWave5DownwardCapNeverNonPositiveInLinearMode(t *testing.T) {
	b := ActiveBoundary(downWave5Count(), Degree1D, 0)
	if b.Price <= 0 {
		t.Fatalf("boundary price must be positive, got %v", b.Price)
	}
	if b.ReasonCode == "wave5_cap" {
		t.Fatalf("impossible non-positive cap must fall back to the origin, got %+v", b)
	}
	if b.Price != 100 {
		t.Fatalf("want origin 100, got %v", b.Price)
	}
}

func TestWave5CapLogModeStaysPositive(t *testing.T) {
	b := ActiveBoundaryWithScale(downWave5Count(), Degree1D, 0, true)
	if b.ReasonCode != "wave5_cap" {
		t.Fatalf("log mode should keep a wave5 cap, got %+v", b)
	}
	if math.Abs(b.Price-12) > 1e-6 {
		t.Fatalf("want log cap 12, got %v", b.Price)
	}
}

func TestResolveLogScale(t *testing.T) {
	bars := []RawBar{{High: 20, Low: 18, Close: 19}, {High: 3, Low: 1, Close: 2}}
	cases := []struct {
		mode ScaleMode
		want bool
	}{{ScaleLinear, false}, {ScaleLog, true}, {ScaleAuto, true}, {"", false}}
	for _, tc := range cases {
		cfg := DefaultConfig()
		cfg.ScaleMode = tc.mode
		got, ratio := cfg.ResolveLogScale(bars)
		if got != tc.want || math.Abs(ratio-20) > 1e-9 {
			t.Fatalf("mode %q: got (%v, %v), want (%v, 20)", tc.mode, got, ratio, tc.want)
		}
	}
	flat := []RawBar{{High: 12, Low: 10, Close: 11}}
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	if got, _ := cfg.ResolveLogScale(flat); got {
		t.Fatal("auto must stay linear below 10x")
	}
}

func TestScaleModeChangesConfigHash(t *testing.T) {
	a, b := DefaultConfig(), DefaultConfig()
	b.ScaleMode = ScaleLog
	if a.Hash() == b.Hash() {
		t.Fatal("scale mode must affect the config hash")
	}
}

func TestScaleFixedModesIgnoreFutureInvalidBars(t *testing.T) {
	bars := syntheticSeriesBars(120, time.Hour)
	for _, mode := range []ScaleMode{ScaleLinear, ScaleLog} {
		t.Run(string(mode), func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.ScaleMode = mode
			base := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
			mutated := append([]RawBar(nil), bars...)
			mutated[90].Low = 0
			mutated[91].High = math.NaN()
			mutated[92].Close = math.Inf(1)
			after := EvaluateSeries(mutated, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
			for i := 0; i < 90; i++ {
				if base[i] != after[i] {
					t.Fatalf("future invalid bar changed fixed %s state at %d", mode, i)
				}
			}
		})
	}
}

func TestLogATRIsScaleFree(t *testing.T) {
	mk := func(k float64) []Bar {
		var bars []Bar
		p := 100.0
		for i := 0; i < 40; i++ {
			q := p * 1.02
			if i%2 == 1 {
				q = p / 1.02
			}
			bars = append(bars, Bar{High: math.Max(p, q) * k, Low: math.Min(p, q) * k, Close: q * k, PeriodEnd: string(rune('A' + i))})
			p = q
		}
		return bars
	}
	a := WilderATRWithScale(mk(1), 14, true)
	b := WilderATRWithScale(mk(1000), 14, true)
	for k, v := range a {
		if math.Abs(v-b[k]) > 1e-9 {
			t.Fatalf("log ATR should not depend on absolute price level: %v vs %v", v, b[k])
		}
	}
}
