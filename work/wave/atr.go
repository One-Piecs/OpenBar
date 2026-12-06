package wave

import "math"

// ATRState maintains incremental Wilder ATR over closed bars in O(1) per bar.
type ATRState struct {
	length    int
	count     int
	sum       float64
	prevClose float64
	hasPrev   bool
	value     float64
	hasValue  bool
}

// NewATRState initializes a Wilder ATR state with the given period (defaults to 14 if <= 0).
func NewATRState(length int) ATRState {
	if length <= 0 {
		length = DefaultATRLength
	}
	return ATRState{length: length}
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
	tr := bar.High - bar.Low
	if s.hasPrev {
		tr = max(tr, math.Abs(bar.High-s.prevClose), math.Abs(bar.Low-s.prevClose))
	}
	s.prevClose = bar.Close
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
	if length <= 0 {
		length = DefaultATRLength
	}
	atr := make(map[string]float64, len(bars))
	state := NewATRState(length)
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
