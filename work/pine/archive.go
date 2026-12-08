package pine

import (
	"errors"
	"time"

	"candle/market"
	"candle/research"
)

// ArchiveContext is for a single retrospective evaluation event on a trusted
// validated ResearchFrame's last bar. It is not historical per-bar state.
type ArchiveContext struct {
	identity   market.ResearchIdentity
	last       market.Bar
	comparison research.Comparison
}

func NewArchiveContext(id market.ResearchIdentity, last market.Bar, chanLeg, waveLeg *research.Leg, asOf time.Time) (*ArchiveContext, error) {
	if id.Pin.Symbol == "" || id.Pin.Scope == "" || id.Pin.Basis == "" || id.Coverage != "unknown" || id.Start < 0 || id.End <= id.Start || id.AsOf < id.End || id.SavedAt < id.AsOf || id.SavedAt > asOf.UnixMilli() || last.T < id.Start || last.T >= id.End || last.Finality != market.FinalityUnknown {
		return nil, errors.New("invalid archive evaluation context")
	}
	c := research.Compare(chanLeg, waveLeg)
	for _, x := range []research.Component{c.Chan, c.Wave} {
		if x.Leg != nil && (x.Leg.From.OpenAt < id.Start || x.Leg.To.OpenAt > last.T) {
			return nil, errors.New("archive geometry outside frame")
		}
	}
	return &ArchiveContext{identity: id, last: last, comparison: c}, nil
}

func archiveAt(m *Machine) *ArchiveContext {
	a := m.env.Archive
	if a == nil || m.env.Current != nil || m.env.Replay != nil || m.parent != nil || len(m.bars) != 1 || m.i != 0 || m.bars[0] != a.last || m.env.Ticker != a.identity.Pin.Symbol || m.env.Period != "1" || m.env.IntervalMs != 60000 || m.env.WaveMode != "unavailable" || m.env.LastClosed {
		return nil
	}
	return a
}

func initArchiveBuiltins() {
	builtinFuncs["research.mode"] = &bfn{compile: func(_ *compiler, _ []cx, _ *callX) (cx, error) {
		return cx{k: kStr, s: func(m *Machine) string {
			if archiveAt(m) != nil {
				return "archived_geometry"
			}
			if currentResearchAt(m) != nil {
				return "current_geometry"
			}
			if replayResearchAt(m) != nil {
				return "recorded_geometry"
			}
			return "unavailable"
		}}, nil
	}}
	number := func(get func(research.Comparison) *int) *bfn {
		return &bfn{compile: func(_ *compiler, _ []cx, _ *callX) (cx, error) {
			eval := func(m *Machine) float64 {
				a := archiveAt(m)
				if a == nil {
					return nan
				}
				v := get(a.comparison)
				if v == nil {
					return nan
				}
				return float64(*v)
			}
			out := numX(eval)
			out.hist = func(m *Machine, back int) float64 {
				if back != 0 {
					return nan
				}
				return eval(m)
			}
			return out, nil
		}}
	}
	builtinFuncs["chan.archive_direction"] = number(func(c research.Comparison) *int { return c.Chan.Direction })
	builtinFuncs["wave.archive_direction"] = number(func(c research.Comparison) *int { return c.Wave.Direction })
	builtinFuncs["fusion.archive_relation"] = number(func(c research.Comparison) *int { return c.Code })
	initCurrentResearchBuiltins()
	initReplayResearchBuiltins()
}
