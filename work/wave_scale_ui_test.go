package main

import (
	"strings"
	"testing"

	"candle/lang"
	"candle/wave"
)

func TestWaveHeadingMarksInvalidatedAndConflictRows(t *testing.T) {
	mk := func(status, label string) *wave.LevelResult {
		return &wave.LevelResult{
			Level:  wave.Degree4H,
			Status: status,
			Active: &wave.ActiveWave{Label: label, Direction: 1},
		}
	}
	lang.Set("")
	if got := waveHeadingText(mk("invalidated", "4")); !strings.Contains(got, "已失效") || strings.Contains(got, "上涨中") {
		t.Fatalf("zh invalidated heading = %q", got)
	}
	if got := waveHeadingText(mk("conflict", "a")); !strings.Contains(got, "结构冲突") {
		t.Fatalf("zh conflict heading = %q", got)
	}
	if got := waveHeadingText(mk("active", "4")); !strings.Contains(got, "上涨中") {
		t.Fatalf("zh active heading = %q", got)
	}
	lang.Set("en")
	defer lang.Set("")
	if got := waveHeadingText(mk("invalidated", "4")); !strings.Contains(got, "Invalidated") {
		t.Fatalf("en invalidated heading = %q", got)
	}
}

func TestWavePrefsScaleModeDefaultsAndMapping(t *testing.T) {
	p := wavePrefs{Preset: "standard", Initialized: true, ScaleMode: "bogus"}
	p.fix()
	if p.ScaleMode != string(wave.ScaleAuto) {
		t.Fatalf("invalid scale mode should reset to auto, got %q", p.ScaleMode)
	}
	p.ScaleMode = string(wave.ScaleLog)
	if got := p.toWaveConfig().ScaleMode; got != wave.ScaleLog {
		t.Fatalf("toWaveConfig scale = %q", got)
	}
	ind := &indicator{Kind: "wave", Params: make([]float64, 13)}
	ind.Params[12] = 1
	if got := waveConfigFromIndicator(ind, defaultWavePrefs()).ScaleMode; got != wave.ScaleLinear {
		t.Fatalf("indicator param should override prefs, got %q", got)
	}
}
