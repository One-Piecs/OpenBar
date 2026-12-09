package v3feed

import "errors"

var ErrNativeCandleStreamUnsupported = errors.New("native candle stream unsupported for requested display basis")

// DesktopCandleEvent is a display-only event, never a research observation.
// A snapshot replaces the whole series, including on reconnect.
type DesktopCandleEvent struct {
	Kind        string
	Generation  uint64
	Bars        []Bar
	Bar         *Bar
	Quality     string
	LocalClosed bool
	Ambiguous   bool
	GapFromMS   int64
	GapToMS     int64
}

// DesktopCandleOrder guards ordered callbacks before they reach the UI.
// A reconnecting event revokes the current generation until a new snapshot.
type DesktopCandleOrder struct {
	generation uint64
	active     bool
}

func (o *DesktopCandleOrder) Accept(e DesktopCandleEvent) error {
	if e.Generation == 0 {
		return ErrInvalid
	}
	switch e.Kind {
	case "snapshot":
		if len(e.Bars) == 0 || e.Generation < o.generation ||
			(e.Generation == o.generation && !o.active) ||
			(o.active && e.Generation > o.generation) {
			return ErrInvalid
		}
		o.generation, o.active = e.Generation, true
	case "reconnecting":
		// A failed attempt may end before producing a snapshot.
		if e.Generation < o.generation || (e.Generation == o.generation && !o.active) {
			return ErrInvalid
		}
		o.generation, o.active = e.Generation, false
	case "bar", "bootstrap", "gap":
		if !o.active || e.Generation != o.generation {
			return ErrInvalid
		}
		if e.Kind == "bar" && e.Bar == nil {
			return ErrInvalid
		}
		if e.Kind == "gap" && (e.GapFromMS <= 0 || e.GapToMS <= e.GapFromMS) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
