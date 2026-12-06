package main

import (
	"testing"

	"candle/wave"
)

func TestWaveFinePresetMinGapOnLoadedIndicator(t *testing.T) {
	ind := &indicator{Kind: "wave", Params: []float64{1, 14, 2}}
	cfg := waveConfigFromIndicator(ind, defaultWavePrefs())
	if cfg.MinGap != 1 {
		t.Fatalf("loaded Fine preset min gap = %d, want 1", cfg.MinGap)
	}
}

func TestWavePresetAndExplicitMinGapPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params []float64
		want   int
	}{
		{"standard", []float64{0, 14, 2}, 2},
		{"macro", []float64{2, 14, 2}, 2},
		{"fine explicit nondefault", []float64{1, 14, 3}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := waveConfigFromIndicator(&indicator{Kind: "wave", Params: tc.params}, defaultWavePrefs())
			if cfg.MinGap != tc.want {
				t.Fatalf("min gap = %d, want %d", cfg.MinGap, tc.want)
			}
		})
	}
	if got := wave.ConfigForPreset(wave.PresetFine).MinGap; got != 1 {
		t.Fatalf("Fine preset source min gap = %d", got)
	}
}
