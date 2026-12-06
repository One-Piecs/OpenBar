package wave

import "math"

// ATRState maintains incremental Wilder ATR over closed bars in O(1) per bar.
type ATRState struct {
	length    int
	logScale  bool
	count     int
	sum       float64
	prevClose float64
	hasPrev   bool
	value     float64
	hasValue  bool
}

// NewATRState initializes a Wilder ATR state with the given period (defaults to 14 if <= 0).
func NewATRState(length int) ATRState {
	return NewATRStateWithScale(length, false)
}

// NewATRStateWithScale initializes a Wilder ATR state with optional log-price transformation.
func NewATRStateWithScale(length int, logScale bool) ATRState {
	if length <= 0 {
		length = DefaultATRLength
	}
	return ATRState{length: length, logScale: logScale}
}

// Clone returns an independent copy of the ATRState.
func (s ATRState) Clone() ATRState { return s }

// Value returns the current positive ATR value, or (0, false) if not yet seeded.
func (s ATRState) Value() (float64, bool) {
	if !s.hasValue || s.value <= 0 {
		return 0, false
	}
	return s.value, true
}

// Update advances the Wilder ATR state with one bar. Unclosed forming bars are ignored
// so live partial ticks never alter the ATR state.
func (s *ATRState) Update(bar Bar) (float64, bool) {
	if bar.IsForming {
		return s.Value()
	}
	hi, lo, cl := bar.High, bar.Low, bar.Close
	if s.logScale {
		if hi <= 0 || lo <= 0 || cl <= 0 {
			return s.Value()
		}
		hi = math.Log(hi)
		lo = math.Log(lo)
		cl = math.Log(cl)
	}
	tr := hi - lo
	if s.hasPrev {
		tr = max(tr, math.Abs(hi-s.prevClose), math.Abs(lo-s.prevClose))
	}
	s.prevClose = cl
	s.hasPrev = true
	s.count++
	if s.count < s.length {
		s.sum += tr
		return 0, false
	}
	if s.count == s.length {
		s.sum += tr
		s.value = s.sum / float64(s.length)
		s.hasValue = true
	} else {
		s.value += (tr - s.value) / float64(s.length)
	}
	return s.Value()
}

// WilderATR computes Wilder ATR over closed bars keyed by PeriodEnd, matching
// WaveDesk's backend/pivots.py:wilder_atr.
func WilderATR(bars []Bar, length int) map[string]float64 {
	return WilderATRWithScale(bars, length, false)
}

// WilderATRWithScale computes Wilder ATR in linear or log-price space over closed bars.
func WilderATRWithScale(bars []Bar, length int, logScale bool) map[string]float64 {
	if length <= 0 {
		length = DefaultATRLength
	}
	atr := make(map[string]float64, len(bars))
	state := NewATRStateWithScale(length, logScale)
	for _, bar := range bars {
		if bar.IsForming {
			continue
		}
		if v, ok := state.Update(bar); ok {
			atr[bar.PeriodEnd] = v
		}
	}
	return atr
}
