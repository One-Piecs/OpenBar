package chanlun

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
)

// EngineID describes algorithm identity, never an order or a signal model.
type EngineID string

const (
	EngineLegacy EngineID = "legacy"
	EngineAdvanced EngineID = "advanced"
	AdvancedAlgorithmVersion = "advanced-mvp/1.0.0"
	ZoneNormal = "normal"
	ZoneOverSeg = "over_seg"
	MomentumDirectionalArea = "directional_area"
	MomentumPeak = "peak"
	MomentumFullArea = "full_area"
	MomentumSlope = "slope"
	DefaultDivergenceThreshold = 0.85
	MinDivergenceThreshold = 0.50
	MaxDivergenceThreshold = 0.99
	FixedMaxB2Retrace = 0.9999
)

// AdvancedConfig contains algorithm-affecting settings only. The zero value
// is invalid; callers must use DefaultAdvancedConfig or supply valid values.
type AdvancedConfig struct {
	Old bool
	ZoneMode string
	Momentum string
	DivergenceThreshold float64
	MaxB2Retrace float64
}

type AlgorithmIdentity struct {
	Engine EngineID
	Version, ConfigHash string
}

func DefaultAdvancedConfig() AdvancedConfig {
	return AdvancedConfig{ZoneMode: ZoneNormal, Momentum: MomentumDirectionalArea,
		DivergenceThreshold: DefaultDivergenceThreshold, MaxB2Retrace: FixedMaxB2Retrace}
}

// ValidAdvancedDivergenceThreshold enforces the frozen decimal .01 grid.
// Stored settings use the same predicate; no implicit epsilon or clamping.
func ValidAdvancedDivergenceThreshold(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x,0) && x >= MinDivergenceThreshold &&
		x <= MaxDivergenceThreshold && x == math.Round(x*100)/100
}

func (c AdvancedConfig) Validate() error {
	switch c.ZoneMode {
	case ZoneNormal, ZoneOverSeg:
	default:
		return fmt.Errorf("invalid advanced zone mode %q", c.ZoneMode)
	}
	switch c.Momentum {
	case MomentumDirectionalArea, MomentumPeak, MomentumFullArea, MomentumSlope:
	default:
		return fmt.Errorf("invalid advanced momentum %q", c.Momentum)
	}
	if !ValidAdvancedDivergenceThreshold(c.DivergenceThreshold) {
		return fmt.Errorf("invalid advanced divergence threshold")
	}
	if c.MaxB2Retrace != FixedMaxB2Retrace {
		return fmt.Errorf("invalid fixed advanced B2 retrace")
	}
	return nil
}

// Identity hashes a versioned, ordered JSON struct. No maps, display options,
// market context, or implicit defaults enter this algorithm configuration hash.
// Invalid configurations (including zero, signed zero, NaN and Inf) are rejected.
func (c AdvancedConfig) Identity() (AlgorithmIdentity, error) {
	if err := c.Validate(); err != nil {
		return AlgorithmIdentity{}, err
	}
	wire := struct {
		SchemaVersion int `json:"schemaVersion"`
		Engine EngineID `json:"engine"`
		Version string `json:"version"`
		Old bool `json:"old"`
		ZoneMode string `json:"zoneMode"`
		Momentum string `json:"momentum"`
		DivergenceThreshold float64 `json:"divergenceThreshold"`
		MaxB2Retrace float64 `json:"maxB2Retrace"`
	}{1, EngineAdvanced, AdvancedAlgorithmVersion, c.Old, c.ZoneMode, c.Momentum,
		c.DivergenceThreshold, c.MaxB2Retrace}
	b, err := json.Marshal(wire)
	if err != nil {
		return AlgorithmIdentity{}, err
	}
	return AlgorithmIdentity{Engine: EngineAdvanced, Version: AdvancedAlgorithmVersion,
		ConfigHash: fmt.Sprintf("%x", sha256.Sum256(b))}, nil
}
