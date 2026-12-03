package main

import (
	"math"

	"candle/market"
)

const (
	chanRegimeVersion         = "wilder-adx14-v1"
	chanRegimePeriod          = 14
	chanRegimeRangeADXBelow   = 20.0
	chanRegimeTrendADXAtLeast = 25.0
	chanRegimeAbsVolatilePct  = 5.0
	chanRegimeRelVolatilePct  = 2.0
	chanRegimeVolatilePctRank = 95.0
	chanRegimeVolLookback     = 252
	chanRegimeMinVolSamples   = 60
	chanFloatEps              = 0x1p-52
)

// chanForecastBar pairs an OHLCV bar with whether it is still forming.
type chanForecastBar struct {
	market.Bar
	Open bool
}

// chanRegime reports closed-candle Wilder ADX14 / DI and ATR14 classification.
type chanRegime struct {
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

func regimeAtLeast(value, threshold float64) bool {
	return value >= threshold || threshold-value <= chanFloatEps*max(1, threshold)*16
}

func priorPercentile(value float64, history []float64) (float64, bool) {
	if len(history) < chanRegimeMinVolSamples {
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

func chanBarValidOHLCV(b market.Bar) bool {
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

// evaluateChanRegime computes causal, closed-candle-only Wilder ADX14 / DI and ATR14 state.
func evaluateChanRegime(bars []chanForecastBar, cutoffMs int64) chanRegime {
	valid := make([]market.Bar, 0, len(bars))
	for _, b := range bars {
		if b.Open || !chanBarValidOHLCV(b.Bar) {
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
	result := chanRegime{
		Version:   chanRegimeVersion,
		Status:    "insufficient",
		State:     "transition",
		Direction: "neutral",
		Samples:   len(valid),
		AsOf:      asOf,
	}

	const period = chanRegimePeriod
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
					result.VolatilityPercentile, result.HasVolatilityPct = priorPercentile(pct, priorATR)
				}
				priorATR = append(priorATR, pct)
				if len(priorATR) > chanRegimeVolLookback {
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

	extreme := regimeAtLeast(result.ATRPct, chanRegimeAbsVolatilePct) ||
		(regimeAtLeast(result.ATRPct, chanRegimeRelVolatilePct) && result.HasVolatilityPct && regimeAtLeast(result.VolatilityPercentile, chanRegimeVolatilePctRank))
	switch {
	case extreme:
		result.State = "volatile"
	case regimeAtLeast(result.ADX, chanRegimeTrendADXAtLeast):
		result.State = "trend"
		if result.PlusDI > result.MinusDI {
			result.Direction = "long"
		} else if result.MinusDI > result.PlusDI {
			result.Direction = "short"
		}
	case !regimeAtLeast(result.ADX, chanRegimeRangeADXBelow):
		result.State = "range"
	default:
		result.State = "transition"
	}
	return result
}
