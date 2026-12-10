package chanlun

import (
	"math"

	"candle/market"
)

const (
	RegimeVersion         = "wilder-adx14-v1"
	RegimePeriod          = 14
	RegimeRangeADXBelow   = 20.0
	RegimeTrendADXAtLeast = 25.0
	RegimeAbsVolatilePct  = 5.0
	RegimeRelVolatilePct  = 2.0
	RegimeVolatilePctRank = 95.0
	RegimeVolLookback     = 252
	RegimeMinVolSamples   = 60
	FloatEps              = 0x1p-52
)

// ForecastBar pairs an OHLCV bar with whether it is still forming.
type ForecastBar struct {
	market.Bar
	Open bool
}

// Regime reports closed-candle Wilder ADX14 / DI and ATR14 classification.
type Regime struct {
	Version              string
	Status               string
	State                string
	Direction            string
	ADX                  float64
	HasADX               bool
	PlusDI, MinusDI      float64
	HasDI                bool
	ATRPct               float64
	HasATRPct            bool
	VolatilityPercentile float64
	HasVolatilityPct     bool
	VolatilitySamples    int
	Samples              int
	AsOf                 int64
}

func RegimeAtLeast(value, threshold float64) bool {
	return value >= threshold || threshold-value <= FloatEps*max(1, threshold)*16
}

func PriorPercentile(value float64, history []float64) (float64, bool) {
	if len(history) < RegimeMinVolSamples {
		return 0, false
	}
	tolerance := 1e-10 * max(1, math.Abs(value))
	var smaller, equal int
	for _, previous := range history {
		if math.Abs(previous-value) <= tolerance {
			equal++
		} else if previous < value {
			smaller++
		}
	}
	return 100 * (float64(smaller) + float64(equal)/2) / float64(len(history)), true
}

func BarValidOHLCV(b market.Bar) bool {
	for _, v := range []float64{b.O, b.H, b.L, b.C, b.V} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	if b.T <= 0 || b.V < 0 {
		return false
	}
	if min(b.O, b.H, b.L, b.C) <= 0 {
		return false
	}
	if b.H < max(b.O, b.C) || b.L > min(b.O, b.C) || b.H < b.L {
		return false
	}
	return true
}

// EvaluateRegime computes causal, closed-candle-only Wilder ADX14 / DI and ATR14 state.
func EvaluateRegime(bars []ForecastBar, cutoffMs int64) Regime {
	valid := make([]market.Bar, 0, len(bars))
	for _, b := range bars {
		if b.Open || !BarValidOHLCV(b.Bar) {
			continue
		}
		if cutoffMs > 0 && b.T > cutoffMs {
			continue
		}
		if len(valid) > 0 && b.T <= valid[len(valid)-1].T {
			continue
		}
		valid = append(valid, b.Bar)
	}

	var asOf int64
	if len(valid) > 0 {
		asOf = valid[len(valid)-1].T
	}
	result := Regime{
		Version:   RegimeVersion,
		Status:    "insufficient",
		State:     "transition",
		Direction: "neutral",
		Samples:   len(valid),
		AsOf:      asOf,
	}

	const period = RegimePeriod
	const decay = float64(period-1) / float64(period)
	var smoothedTR, smoothedPlusDM, smoothedMinusDM, atr, dxSeed, adx float64
	var hasADX bool
	var priorATR []float64

	for i := 1; i < len(valid); i++ {
		previous, current := valid[i-1], valid[i]
		tr := max(current.H-current.L, math.Abs(current.H-previous.C), math.Abs(current.L-previous.C))
		up, down := current.H-previous.H, previous.L-current.L
		var plusDM, minusDM float64
		if up > down && up > 0 {
			plusDM = up
		}
		if down > up && down > 0 {
			minusDM = down
		}
		if i < period {
			smoothedTR += tr / period
			smoothedPlusDM += plusDM / period
			smoothedMinusDM += minusDM / period
		} else {
			smoothedTR = smoothedTR*decay + tr/period
			smoothedPlusDM = smoothedPlusDM*decay + plusDM/period
			smoothedMinusDM = smoothedMinusDM*decay + minusDM/period
			var plusDI, minusDI float64
			if smoothedTR > 0 {
				plusDI = 100 * (smoothedPlusDM / smoothedTR)
				minusDI = 100 * (smoothedMinusDM / smoothedTR)
			}
			sumDI := plusDI + minusDI
			var dx float64
			if sumDI > 0 {
				dx = 100 * math.Abs(plusDI-minusDI) / sumDI
			}
			result.PlusDI = plusDI
			result.MinusDI = minusDI
			result.HasDI = true
			if i <= 2*period-1 {
				dxSeed += dx / period
				if i == 2*period-1 {
					adx = dxSeed
					hasADX = true
				}
			} else {
				adx = adx*decay + dx/period
			}
		}

		if i <= period {
			atr += tr / period
		} else {
			atr = atr*decay + tr/period
		}

		if i >= period {
			pct := (atr / current.C) * 100
			if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
				result.ATRPct = pct
				result.HasATRPct = true
				if i == len(valid)-1 {
					result.VolatilitySamples = len(priorATR)
					result.VolatilityPercentile, result.HasVolatilityPct = PriorPercentile(pct, priorATR)
				}
				priorATR = append(priorATR, pct)
				if len(priorATR) > RegimeVolLookback {
					priorATR = priorATR[1:]
				}
			} else {
				result.ATRPct = 0
				result.HasATRPct = false
				if i == len(valid)-1 {
					result.VolatilitySamples = len(priorATR)
					result.VolatilityPercentile = 0
					result.HasVolatilityPct = false
				}
			}
		}
	}

	if !hasADX || math.IsNaN(adx) || math.IsInf(adx, 0) || !result.HasATRPct {
		return result
	}
	result.ADX = min(100, max(0, adx))
	result.HasADX = true
	result.Status = "ready"

	extreme := RegimeAtLeast(result.ATRPct, RegimeAbsVolatilePct) ||
		(RegimeAtLeast(result.ATRPct, RegimeRelVolatilePct) && result.HasVolatilityPct && RegimeAtLeast(result.VolatilityPercentile, RegimeVolatilePctRank))
	switch {
	case extreme:
		result.State = "volatile"
	case RegimeAtLeast(result.ADX, RegimeTrendADXAtLeast):
		result.State = "trend"
		if result.PlusDI > result.MinusDI {
			result.Direction = "long"
		} else if result.MinusDI > result.PlusDI {
			result.Direction = "short"
		}
	case !RegimeAtLeast(result.ADX, RegimeRangeADXBelow):
		result.State = "range"
	default:
		result.State = "transition"
	}
	return result
}
