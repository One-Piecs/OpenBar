package main

import (
	"encoding/json"
	"math"
	"testing"

	"candle/wave"
)

func TestWavePresetFineEffectiveParams(t *testing.T) {
	prefs := defaultWavePrefs()
	prefs.Preset = string(wave.PresetFine)
	prefCfg := prefs.toWaveConfig()
	want := wave.ConfigForPreset(wave.PresetFine)
	if prefCfg.MinGap != want.MinGap || math.Abs(prefCfg.Factor(wave.Degree1D)-want.Factor(wave.Degree1D)) > 1e-9 {
		t.Fatalf("wavePrefs.toWaveConfig() Fine clobbered preset params: got (gap=%d, fac1D=%v), want (%d, %v)",
			prefCfg.MinGap, prefCfg.Factor(wave.Degree1D), want.MinGap, want.Factor(wave.Degree1D))
	}

	ind := &indicator{Kind: "wave", Params: []float64{1}}
	ind.fix()
	cfg := waveConfigFromIndicator(ind, defaultWavePrefs())
	if cfg.Preset != wave.PresetFine || cfg.MinGap != 1 || math.Abs(cfg.Factor(wave.Degree1D)-1.5) > 1e-9 {
		t.Fatalf("Fine indicator config mismatch: %+v", cfg)
	}
	if len(ind.Params) > 2 && ind.Params[2] != 1 {
		t.Fatalf("Fine indicator Params[2] out of sync: %v, want 1", ind.Params[2])
	}
}

func TestWavePresetMacroEffectiveParams(t *testing.T) {
	prefs := defaultWavePrefs()
	prefs.Preset = string(wave.PresetMacro)
	prefCfg := prefs.toWaveConfig()
	want := wave.ConfigForPreset(wave.PresetMacro)
	if prefCfg.MinGap != want.MinGap || math.Abs(prefCfg.Factor(wave.Degree1D)-want.Factor(wave.Degree1D)) > 1e-9 {
		t.Fatalf("wavePrefs.toWaveConfig() Macro clobbered preset params: got (gap=%d, fac1D=%v), want (%d, %v)",
			prefCfg.MinGap, prefCfg.Factor(wave.Degree1D), want.MinGap, want.Factor(wave.Degree1D))
	}

	ind := &indicator{Kind: "wave", Params: []float64{2}}
	ind.fix()
	cfg := waveConfigFromIndicator(ind, defaultWavePrefs())
	if cfg.Preset != wave.PresetMacro || cfg.MinGap != 2 || math.Abs(cfg.Factor(wave.Degree1D)-2.5) > 1e-9 {
		t.Fatalf("Macro indicator config mismatch: %+v", cfg)
	}
}

func TestWaveExplicitOverrideWinsOverPreset(t *testing.T) {
	ind := &indicator{Kind: "wave", Params: []float64{1}}
	ind.fix()
	// Explicitly set MinGap=2 while keeping PresetFine (where Fine default is 1).
	applyWaveIndicatorParamChange(ind, 2, 2)
	applyWaveIndicatorParamChange(ind, 1, 21)
	applyWaveIndicatorParamChange(ind, 12, 2) // ScaleLog

	// Survives JSON roundtrip and fix() without reverting MinGap=2 back to 1.
	raw, err := json.Marshal(ind)
	if err != nil {
		t.Fatal(err)
	}
	var loaded indicator
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	loaded.fix()

	cfg := waveConfigFromIndicator(&loaded, defaultWavePrefs())
	if loaded.Wave.BasePreset != wave.PresetFine || cfg.Preset != wave.PresetCustom ||
		cfg.MinGap != 2 || cfg.ATRLength != 21 || cfg.ScaleMode != wave.ScaleLog ||
		math.Abs(cfg.Factor(wave.Degree1D)-1.5) > 1e-9 {
		t.Fatalf("explicit overrides lost: base=%s cfg=%+v", loaded.Wave.BasePreset, cfg)
	}
	if loaded.Params[2] != 2 || loaded.Params[1] != 21 || loaded.Params[12] != 2 {
		t.Fatalf("Params out of sync after reload: %+v", loaded.Params)
	}
}

func TestWavePresetSwitchClearsNonOverriddenParams(t *testing.T) {
	ind := &indicator{Kind: "wave", Params: []float64{1}}
	ind.fix()
	// Switching Fine -> Macro resets preset params (MinGap 1->2, Factors) and clears old ATR override if switched cleanly.
	applyWaveIndicatorParamChange(ind, 1, 20)
	switchWaveIndicatorPreset(ind, wave.PresetMacro)
	cfg := waveConfigFromIndicator(ind, defaultWavePrefs())
	if cfg.Preset != wave.PresetMacro || cfg.ATRLength != wave.DefaultATRLength || cfg.MinGap != 2 || ind.Params[2] != 2 {
		t.Fatalf("preset switch failed to apply Macro defaults: cfg=%+v params=%+v", cfg, ind.Params)
	}
}

func TestWaveResetToPresetClearsOverrides(t *testing.T) {
	ind := &indicator{Kind: "wave", Params: []float64{1}}
	ind.fix()
	applyWaveIndicatorParamChange(ind, 1, 25)
	applyWaveIndicatorParamChange(ind, 2, 4)
	applyWaveIndicatorParamChange(ind, 9, 1)
	applyWaveIndicatorParamChange(ind, 12, 2)

	resetWaveIndicatorToPreset(ind)
	cfg := waveConfigFromIndicator(ind, defaultWavePrefs())
	want := wave.ConfigForPreset(wave.PresetFine)
	if cfg.Preset != wave.PresetFine || cfg.ATRLength != want.ATRLength || cfg.MinGap != want.MinGap || cfg.AllowETFOverlap {
		t.Fatalf("reset to preset left stale overrides: %+v", cfg)
	}
	if ind.Params[1] != float64(want.ATRLength) || ind.Params[2] != float64(want.MinGap) || ind.Params[12] != 0 {
		t.Fatalf("Params not reset cleanly: %+v", ind.Params)
	}
}

func TestWaveLegacySettingsMigration(t *testing.T) {
	// Legacy SchemaVersion 0 JSON without Wave struct: Fine with generic default MinGap=2 migrates cleanly to 1.
	legacyFine := indicator{Kind: "wave", Params: []float64{1, 14, 2}}
	legacyFine.fix()
	if legacyFine.Wave == nil || legacyFine.Wave.SchemaVersion != waveIndicatorConfigVersion {
		t.Fatalf("missing SchemaVersion 2 migration: %+v", legacyFine.Wave)
	}
	cfg := waveConfigFromIndicator(&legacyFine, defaultWavePrefs())
	if cfg.MinGap != 1 || legacyFine.Params[2] != 1 {
		t.Fatalf("legacy Fine MinGap=2 failed migration: minGap=%d param2=%v", cfg.MinGap, legacyFine.Params[2])
	}

	// Legacy explicit non-default MinGap=3 is preserved as an explicit override.
	legacyExplicit := indicator{Kind: "wave", Params: []float64{1, 18, 3}}
	legacyExplicit.fix()
	cfgExp := waveConfigFromIndicator(&legacyExplicit, defaultWavePrefs())
	if cfgExp.MinGap != 3 || cfgExp.ATRLength != 18 || !legacyExplicit.Wave.Overrides["min_gap"] {
		t.Fatalf("legacy explicit override lost during migration: cfg=%+v wave=%+v", cfgExp, legacyExplicit.Wave)
	}
}

func TestWaveCustomPresetPreserved(t *testing.T) {
	prefs := defaultWavePrefs()
	prefs.Preset = string(wave.PresetCustom)
	prefs.ATRLength = 22
	prefs.MinGap = 5
	prefs.Factors = map[string]float64{string(wave.Degree1D): 3.1}

	ind := &indicator{Kind: "wave", Params: []float64{3}}
	ind.fix()
	if ind.Wave.BasePreset != wave.PresetCustom || ind.Params[0] != 3 {
		t.Fatalf("PresetCustom was overwritten during fix(): %+v params=%+v", ind.Wave, ind.Params)
	}
	cfg := waveConfigFromIndicator(ind, prefs)
	if cfg.Preset != wave.PresetCustom || cfg.ATRLength != 22 || cfg.MinGap != 5 || math.Abs(cfg.Factor(wave.Degree1D)-3.1) > 1e-9 {
		t.Fatalf("PresetCustom prefs not preserved: %+v", cfg)
	}
}

func TestWaveMultipleIndicatorsIndependentConfig(t *testing.T) {
	a := testApp()
	wk, _ := kindOf("wave")
	ak, _ := kindOf("autofib")
	a.addIndicator(ak)
	a.addIndicator(wk)
	a.addIndicator(wk)

	// Identify autofib + two wave indicators.
	var fibInd, w1, w2 *indicator
	for i := range a.indicators {
		ind := &a.indicators[i]
		switch {
		case ind.Kind == "autofib":
			fibInd = ind
		case w1 == nil:
			w1 = ind
		default:
			w2 = ind
		}
	}
	applyWaveIndicatorParamChange(fibInd, 0, 2) // autofib Macro
	applyWaveIndicatorParamChange(w1, 0, 1)     // wave1 Fine
	applyWaveIndicatorParamChange(w2, 0, 2)     // wave2 Macro
	applyWaveIndicatorParamChange(w2, 2, 4)     // wave2 explicit MinGap=4

	c1 := waveConfigFromIndicator(w1, a.set.Wave)
	c2 := waveConfigFromIndicator(w2, a.set.Wave)
	if w1.Wave.BasePreset != wave.PresetFine || c1.Preset != wave.PresetFine || c1.MinGap != 1 ||
		w2.Wave.BasePreset != wave.PresetMacro || c2.Preset != wave.PresetCustom || c2.MinGap != 4 ||
		math.Abs(c2.Factor(wave.Degree1D)-2.5) > 1e-9 {
		t.Fatalf("indicators cross-contaminated: w1=%+v w2=%+v", c1, c2)
	}

	// pineEnv and activeWaveIndicator must deterministically select visible "wave", ignoring earlier "autofib".
	if active := a.activeWaveIndicator(); active != w1 {
		t.Fatalf("activeWaveIndicator selected %v instead of first visible wave %v", active, w1)
	}
	env, _ := a.pineEnv()
	if env.WaveConfig == nil || env.WaveConfig.Preset != wave.PresetFine {
		t.Fatalf("pineEnv selected wrong wave config: %+v", env.WaveConfig)
	}
}
