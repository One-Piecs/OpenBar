package wave

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Preset identifies a named sensitivity parameter set.
type Preset string

const (
	PresetFine     Preset = "fine"
	PresetStandard Preset = "standard"
	PresetMacro    Preset = "macro"
	PresetCustom   Preset = "custom"
)

// ScaleMode controls whether wave calculations use linear prices, log prices, or auto-switch.
type ScaleMode string

const (
	ScaleLinear ScaleMode = "linear"
	ScaleLog    ScaleMode = "log"
	ScaleAuto   ScaleMode = "auto"

	// AutoLogPriceRatio triggers log scaling in ScaleAuto mode when the visible prefix spans 10x.
	AutoLogPriceRatio = 10.0
)

const (
	DefaultATRLength       = 14
	DefaultETFOverlapRatio = 0.03
)

var (
	// DefaultRetracements are the standard WaveDesk retracement levels.
	DefaultRetracements = []float64{0.236, 0.382, 0.500, 0.618, 0.786}
	// DefaultExtensions are the standard WaveDesk extension levels.
	DefaultExtensions = []float64{1.272, 1.618}

	// KnownETFs mirrors WaveDesk's known ETF fallback when asset type is unknown.
	KnownETFs = map[string]bool{
		"SPY":  true,
		"QQQ":  true,
		"SOXX": true,
		"DIA":  true,
		"IWM":  true,
	}

	presetTables = map[Preset]struct {
		factors map[Degree]float64
		minGap  int
	}{
		PresetFine: {
			factors: map[Degree]float64{
				Degree3M: 1.2, Degree1M: 1.3, Degree1W: 1.4, Degree1D: 1.5, Degree4H: 1.5, Degree1H: 1.6,
				Degree30m: 1.6, Degree15m: 1.7, Degree5m: 1.8, Degree1m: 2.0,
			},
			minGap: 1,
		},
		PresetStandard: {
			factors: map[Degree]float64{
				Degree3M: 1.4, Degree1M: 1.5, Degree1W: 1.6, Degree1D: 1.8, Degree4H: 1.8, Degree1H: 2.0,
				Degree30m: 2.0, Degree15m: 2.0, Degree5m: 2.2, Degree1m: 2.4,
			},
			minGap: 2,
		},
		PresetMacro: {
			factors: map[Degree]float64{
				Degree3M: 1.8, Degree1M: 2.0, Degree1W: 2.2, Degree1D: 2.5, Degree4H: 2.2, Degree1H: 2.5,
				Degree30m: 2.5, Degree15m: 2.6, Degree5m: 2.8, Degree1m: 3.0,
			},
			minGap: 2,
		},
	}
)

// Config holds all configurable parameters for the Elliott Wave engine.
type Config struct {
	Preset             Preset             `json:"preset"`
	ATRLength          int                `json:"atr_length"`
	Factors            map[Degree]float64 `json:"factors"`
	MinGap             int                `json:"min_gap"`
	Degrees            []Degree           `json:"degrees"`
	AllowETFOverlap    bool               `json:"allow_etf_overlap"`
	ETFOverlapRatio    float64            `json:"etf_overlap_ratio"`
	RetracementRatios  []float64          `json:"retracement_ratios"`
	ExtensionRatios    []float64          `json:"extension_ratios"`
	EnableIntradayExt  bool               `json:"enable_intraday_ext"`
	IncludeProvisional bool               `json:"include_provisional"`
	ScaleMode          ScaleMode          `json:"scale_mode"`
}

// DefaultConfig returns the standard sensitivity configuration.
func DefaultConfig() Config {
	return ConfigForPreset(PresetStandard)
}

// ConfigForPreset constructs a validated configuration for preset (falling back to Standard).
func ConfigForPreset(preset Preset) Config {
	spec, ok := presetTables[preset]
	if !ok {
		preset = PresetStandard
		spec = presetTables[PresetStandard]
	}
	factors := make(map[Degree]float64, len(spec.factors))
	for k, v := range spec.factors {
		factors[k] = v
	}
	return Config{
		Preset:             preset,
		ATRLength:          DefaultATRLength,
		Factors:            factors,
		MinGap:             spec.minGap,
		Degrees:            slices.Clone(StandardDegrees),
		AllowETFOverlap:    false,
		ETFOverlapRatio:    DefaultETFOverlapRatio,
		RetracementRatios:  slices.Clone(DefaultRetracements),
		ExtensionRatios:    slices.Clone(DefaultExtensions),
		IncludeProvisional: true,
		ScaleMode:          ScaleLinear,
	}
}

// Clone returns a deep copy of Config.
func (c Config) Clone() Config {
	out := c
	if c.Factors != nil {
		out.Factors = make(map[Degree]float64, len(c.Factors))
		for k, v := range c.Factors {
			out.Factors[k] = v
		}
	}
	out.Degrees = slices.Clone(c.Degrees)
	out.RetracementRatios = slices.Clone(c.RetracementRatios)
	out.ExtensionRatios = slices.Clone(c.ExtensionRatios)
	return out
}

// Validate normalizes and clamps Config fields into safe operating ranges.
func (c Config) Validate() Config {
	def := DefaultConfig()
	out := c.Clone()
	if out.ATRLength < 2 || out.ATRLength > 200 {
		out.ATRLength = DefaultATRLength
	}
	if out.MinGap < 1 || out.MinGap > 20 {
		out.MinGap = def.MinGap
	}
	if out.ETFOverlapRatio <= 0 || out.ETFOverlapRatio > 0.25 || math.IsNaN(out.ETFOverlapRatio) {
		out.ETFOverlapRatio = DefaultETFOverlapRatio
	}
	if out.Factors == nil {
		out.Factors = make(map[Degree]float64, len(def.Factors))
	}
	for d, v := range def.Factors {
		cur, ok := out.Factors[d]
		if !ok || math.IsNaN(cur) || math.IsInf(cur, 0) || cur < 0.2 || cur > 8.0 {
			out.Factors[d] = v
		}
	}
	if len(out.Degrees) == 0 {
		out.Degrees = slices.Clone(StandardDegrees)
	} else {
		seen := make(map[Degree]bool, len(out.Degrees))
		var valid []Degree
		for _, d := range StandardDegrees {
			if slices.Contains(out.Degrees, d) && !seen[d] {
				seen[d] = true
				valid = append(valid, d)
			}
		}
		if out.EnableIntradayExt {
			for _, d := range IntradayExtensionDegrees {
				if slices.Contains(out.Degrees, d) && !seen[d] {
					seen[d] = true
					valid = append(valid, d)
				}
			}
		}
		if len(valid) == 0 {
			valid = slices.Clone(StandardDegrees)
		}
		out.Degrees = valid
	}
	if len(out.RetracementRatios) == 0 {
		out.RetracementRatios = slices.Clone(DefaultRetracements)
	}
	if len(out.ExtensionRatios) == 0 {
		out.ExtensionRatios = slices.Clone(DefaultExtensions)
	}
	out.ScaleMode = NormalizeScaleMode(string(out.ScaleMode))
	out.Preset = out.DetectPreset()
	return out
}

// NormalizeScaleMode maps a raw string to a valid ScaleMode (defaulting to ScaleLinear).
func NormalizeScaleMode(mode string) ScaleMode {
	switch ScaleMode(strings.ToLower(strings.TrimSpace(mode))) {
	case ScaleLog:
		return ScaleLog
	case ScaleAuto:
		return ScaleAuto
	default:
		return ScaleLinear
	}
}

// ResolveLogScale reports whether log scaling should be used for bars and returns max/min price span ratio.
func (c Config) ResolveLogScale(bars []RawBar) (useLog bool, spanRatio float64) {
	var span autoScaleSpan
	for _, b := range bars {
		span.add(b)
	}
	spanRatio = span.ratio()
	switch NormalizeScaleMode(string(c.ScaleMode)) {
	case ScaleLog:
		return true, spanRatio
	case ScaleAuto:
		if span.hasNonPositive {
			return false, spanRatio
		}
		return spanRatio >= AutoLogPriceRatio, spanRatio
	default:
		return false, spanRatio
	}
}

// autoScaleSpan is the causal state needed to decide Auto scale from a visible
// prefix without rescanning historical bars on every step.
type autoScaleSpan struct {
	minPositive    float64
	maxPositive    float64
	hasPositive    bool
	hasNonPositive bool
}

func (s *autoScaleSpan) add(b RawBar) {
	if b.Open < 0 {
		s.hasNonPositive = true
	} else if b.Open > 0 && !math.IsNaN(b.Open) && !math.IsInf(b.Open, 0) {
		if !s.hasPositive || b.Open < s.minPositive {
			s.minPositive = b.Open
		}
		if !s.hasPositive || b.Open > s.maxPositive {
			s.maxPositive = b.Open
		}
		s.hasPositive = true
	}
	for _, p := range [...]float64{b.High, b.Low, b.Close} {
		if p <= 0 {
			s.hasNonPositive = true
			continue
		}
		if math.IsNaN(p) || math.IsInf(p, 0) {
			continue
		}
		if !s.hasPositive || p < s.minPositive {
			s.minPositive = p
		}
		if !s.hasPositive || p > s.maxPositive {
			s.maxPositive = p
		}
		s.hasPositive = true
	}
}

func (s autoScaleSpan) ratio() float64 {
	if !s.hasPositive || s.minPositive <= 0 {
		return 1
	}
	return s.maxPositive / s.minPositive
}

// DetectPreset returns Fine/Standard/Macro when factors and minGap match, else Custom.
func (c Config) DetectPreset() Preset {
	for _, p := range []Preset{PresetFine, PresetStandard, PresetMacro} {
		spec := presetTables[p]
		if c.MinGap != spec.minGap || c.ATRLength != DefaultATRLength {
			continue
		}
		matched := true
		for _, d := range StandardDegrees {
			if math.Abs(c.Factor(d)-spec.factors[d]) > 1e-9 {
				matched = false
				break
			}
		}
		if matched {
			return p
		}
	}
	return PresetCustom
}

// Factor returns the configured ATR reversal multiplier for degree d.
func (c Config) Factor(d Degree) float64 {
	if v, ok := c.Factors[d]; ok && v > 0 {
		return v
	}
	if v, ok := presetTables[PresetStandard].factors[d]; ok {
		return v
	}
	return 1.8
}

// ActiveOverlap returns the Wave-4/Wave-1 overlap allowance for the given instrument.
func (c Config) ActiveOverlap(symbol, assetType string) float64 {
	if !c.AllowETFOverlap {
		return 0
	}
	upperType := strings.ToUpper(strings.TrimSpace(assetType))
	cleanSym := strings.ToUpper(strings.TrimSpace(symbol))
	if i := strings.IndexByte(cleanSym, ':'); i >= 0 {
		cleanSym = cleanSym[i+1:]
	}
	if upperType == "ETF" || (upperType == "" || upperType == "UNKNOWN") && KnownETFs[cleanSym] {
		if c.ETFOverlapRatio > 0 {
			return c.ETFOverlapRatio
		}
		return DefaultETFOverlapRatio
	}
	return 0
}

// Hash produces a stable canonical SHA-256 hash of all analysis-affecting config fields.
func (c Config) Hash() string {
	v := c.Validate()
	var b strings.Builder
	b.Grow(256)
	b.WriteString(AlgorithmVersion)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(v.ATRLength))
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(v.MinGap))
	b.WriteByte('|')
	b.WriteString(strconv.FormatBool(v.AllowETFOverlap))
	b.WriteByte('|')
	b.WriteString(strconv.FormatFloat(v.ETFOverlapRatio, 'g', 12, 64))
	b.WriteByte('|')
	b.WriteString(strconv.FormatBool(v.EnableIntradayExt))
	b.WriteByte('|')
	b.WriteString(string(v.ScaleMode))
	b.WriteByte('|')
	for _, d := range v.Degrees {
		b.WriteString(string(d))
		b.WriteByte('=')
		b.WriteString(strconv.FormatFloat(v.Factor(d), 'g', 12, 64))
		b.WriteByte(',')
	}
	b.WriteByte('|')
	for _, r := range v.RetracementRatios {
		b.WriteString(strconv.FormatFloat(r, 'g', 12, 64))
		b.WriteByte(',')
	}
	b.WriteByte('|')
	for _, r := range v.ExtensionRatios {
		b.WriteString(strconv.FormatFloat(r, 'g', 12, 64))
		b.WriteByte(',')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:12])
}
