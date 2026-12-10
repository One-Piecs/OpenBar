package main

import (
	"maps"
	"math"
	"slices"

	"candle/wave"
)

// wavePrefs stores persisted Elliott Wave parameters and layer preferences.
type wavePrefs struct {
	Preset             string             `json:",omitempty"`
	ATRLength          int                `json:",omitempty"`
	Factors            map[string]float64 `json:",omitempty"`
	MinGap             int                `json:",omitempty"`
	Degrees            []string           `json:",omitempty"`
	AllowETFOverlap    bool               `json:",omitempty"`
	RetracementRatios  []float64          `json:",omitempty"`
	ExtensionRatios    []float64          `json:",omitempty"`
	EnableIntradayExt  bool               `json:",omitempty"`
	IncludeProvisional bool               `json:",omitempty"`
	ShowParent         bool               `json:",omitempty"`
	ShowSubwaves       bool               `json:",omitempty"`
	ShowFibonacci      bool               `json:",omitempty"`
	ShowScenarios      bool               `json:",omitempty"`
	ShowDefense        bool               `json:",omitempty"`
	LineWidth          float64            `json:",omitempty"`
	Opacity            float64            `json:",omitempty"`
	Initialized        bool               `json:",omitempty"`
	// ScaleMode is "auto" (log when price span >= 10x), "linear" or "log".
	ScaleMode string `json:",omitempty"`
}

func defaultWavePrefs() wavePrefs {
	cfg := wave.DefaultConfig()
	factors := make(map[string]float64, len(wave.StandardDegrees))
	degrees := make([]string, len(wave.StandardDegrees))
	for i, d := range wave.StandardDegrees {
		factors[string(d)] = cfg.Factor(d)
		degrees[i] = string(d)
	}
	return wavePrefs{
		Preset:             string(wave.PresetStandard),
		ATRLength:          cfg.ATRLength,
		Factors:            factors,
		MinGap:             cfg.MinGap,
		Degrees:            degrees,
		RetracementRatios:  slices.Clone(cfg.RetracementRatios),
		ExtensionRatios:    slices.Clone(cfg.ExtensionRatios),
		IncludeProvisional: true,
		ShowParent:         true,
		ShowSubwaves:       true,
		ShowFibonacci:      true,
		ShowScenarios:      true,
		ShowDefense:        true,
		LineWidth:          1.6,
		Opacity:            0.85,
		Initialized:        true,
		ScaleMode:          string(wave.ScaleAuto),
	}
}

func (p *wavePrefs) fix() {
	if !p.Initialized && p.Preset == "" && p.ATRLength == 0 && len(p.Factors) == 0 {
		*p = defaultWavePrefs()
		return
	}
	p.Initialized = true
	def := defaultWavePrefs()
	switch wave.ScaleMode(p.ScaleMode) {
	case wave.ScaleAuto, wave.ScaleLinear, wave.ScaleLog:
	default:
		p.ScaleMode = def.ScaleMode
	}
	if p.ATRLength < 2 || p.ATRLength > 200 {
		p.ATRLength = def.ATRLength
	}
	if p.MinGap < 1 || p.MinGap > 20 {
		p.MinGap = def.MinGap
	}
	if p.Factors == nil {
		p.Factors = def.Factors
	} else {
		for k, v := range def.Factors {
			if cur, ok := p.Factors[k]; !ok || cur < 0.2 || cur > 8.0 {
				p.Factors[k] = v
			}
		}
	}
	if len(p.Degrees) == 0 {
		p.Degrees = def.Degrees
	}
	if len(p.RetracementRatios) == 0 {
		p.RetracementRatios = def.RetracementRatios
	}
	if len(p.ExtensionRatios) == 0 {
		p.ExtensionRatios = def.ExtensionRatios
	}
	if p.LineWidth < 0.8 || p.LineWidth > 5.0 {
		p.LineWidth = def.LineWidth
	}
	if p.Opacity < 0.2 || p.Opacity > 1.0 {
		p.Opacity = def.Opacity
	}
}

func (p wavePrefs) toWaveConfig() wave.Config {
	preset := wave.Preset(p.Preset)
	if preset == "" {
		preset = wave.PresetStandard
	}
	std := wave.ConfigForPreset(wave.PresetStandard)
	cfg := wave.ConfigForPreset(preset)
	if preset == wave.PresetCustom || (p.ATRLength >= 2 && p.ATRLength != std.ATRLength) {
		if p.ATRLength >= 2 {
			cfg.ATRLength = p.ATRLength
		}
	}
	if preset == wave.PresetCustom || (p.MinGap >= 1 && p.MinGap != std.MinGap) {
		if p.MinGap >= 1 {
			cfg.MinGap = p.MinGap
		}
	}
	for k, v := range p.Factors {
		if v >= 0.2 && v <= 8.0 && (preset == wave.PresetCustom || math.Abs(v-std.Factor(wave.Degree(k))) > 1e-9) {
			cfg.Factors[wave.Degree(k)] = v
		}
	}
	if len(p.Degrees) > 0 {
		degs := make([]wave.Degree, 0, len(p.Degrees))
		for _, s := range p.Degrees {
			degs = append(degs, wave.Degree(s))
		}
		cfg.Degrees = degs
	}
	cfg.AllowETFOverlap = p.AllowETFOverlap
	if len(p.RetracementRatios) > 0 {
		cfg.RetracementRatios = slices.Clone(p.RetracementRatios)
	}
	if len(p.ExtensionRatios) > 0 {
		cfg.ExtensionRatios = slices.Clone(p.ExtensionRatios)
	}
	cfg.EnableIntradayExt = p.EnableIntradayExt
	cfg.IncludeProvisional = p.IncludeProvisional
	if p.ScaleMode != "" {
		cfg.ScaleMode = wave.NormalizeScaleMode(p.ScaleMode)
	}
	return cfg.Validate()
}

const waveIndicatorConfigVersion = 2

// waveIndicatorConfig stores per-indicator Elliott Wave preset selection and explicit field overrides.
type waveIndicatorConfig struct {
	SchemaVersion      int                     `json:",omitempty"`
	BasePreset         wave.Preset             `json:",omitempty"`
	Overrides          map[string]bool         `json:",omitempty"`
	ATRLength          int                     `json:",omitempty"`
	MinGap             int                     `json:",omitempty"`
	ScaleMode          wave.ScaleMode          `json:",omitempty"`
	Factors            map[wave.Degree]float64 `json:",omitempty"`
	Degrees            []wave.Degree           `json:",omitempty"`
	AllowETFOverlap    bool                    `json:",omitempty"`
	RetracementRatios  []float64               `json:",omitempty"`
	ExtensionRatios    []float64               `json:",omitempty"`
	EnableIntradayExt  bool                    `json:",omitempty"`
	IncludeProvisional bool                    `json:",omitempty"`
}

func cloneWaveIndicatorConfig(src *waveIndicatorConfig) *waveIndicatorConfig {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Overrides = maps.Clone(src.Overrides)
	cp.Factors = maps.Clone(src.Factors)
	cp.Degrees = slices.Clone(src.Degrees)
	cp.RetracementRatios = slices.Clone(src.RetracementRatios)
	cp.ExtensionRatios = slices.Clone(src.ExtensionRatios)
	return &cp
}
