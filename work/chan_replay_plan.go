package main

import (
	"slices"

	"candle/market"
)

type chanReplayPlanInput struct {
	generation, replayGeneration int
	source                       *marketSourceEpoch
	symbol, interval, scope      string
	old, rth                     bool
}

type chanReplayPlanState struct {
	input   chanReplayPlanInput
	hash    uint64
	pending bool
}

func (a *application) chanReplayPlanInput(old bool) chanReplayPlanInput {
	scope, _, _ := a.chanMarketIdentity()
	return chanReplayPlanInput{
		generation: a.gen, replayGeneration: a.analysisReplayGen,
		source: a.cell.marketSource, symbol: a.symbol, interval: a.interval, scope: scope,
		old: old, rth: a.chanRTH(),
	}
}

// Advance replay plans on closed bars independently of higher-period analysis.
// Rebuilding a history stays in the background; appending bars reuses the
// current frozen plans.
func (a *application) syncChanReplayPlans(ind *indicator, s *series, bars []market.Bar) {
	old := ind.Params[0] != 0
	input := a.chanReplayPlanInput(old)
	state := s.replayPlan
	if state == nil || state.input != input {
		state = &chanReplayPlanState{input: input}
		s.replayPlan = state
		s.planReady = false
	}
	if s.planReady && s.planReplay {
		if len(s.planBars) == len(bars) && state.hash == s.chanInputHash {
			return
		}
		if plans, ok := resumeChanPlans(bars, old, s.plans, s.planLast, s.planBars); ok {
			s.applyChanReplayPlans(plans, bars, s.chanInputHash)
			return
		}
		s.planReady = false
	}
	if state.pending {
		return
	}
	state.pending = true
	cell, id := a.cell, ind.ID
	work := a.chanWorkContext()
	snapshot := slices.Clone(bars)
	a.spawn(func() {
		plans := rebuildChanPlans(snapshot, old)
		a.post(func() {
			a.on(cell, func() {
				state.pending = false
				current := a.indicatorByID(id)
				if work.Err() != nil || !a.replay.active || !a.chanDataFresh() ||
					cell.series[id] != s || s.replayPlan != state ||
					current == nil || current.Kind != forkChanKind || len(current.Params) == 0 ||
					a.chanReplayPlanInput(current.Params[0] != 0) != input {
					return
				}
				a.finishChanReplayPlans(s, snapshot, plans, old)
				a.repaintAnalysisResult(cell)
			})
		})
	})
}

func (a *application) finishChanReplayPlans(s *series, snapshot []market.Bar, plans [2]chanPlan, old bool) {
	bars := a.chanClosedInput()
	// A late worker may have started on an earlier cut. Catch up only if its
	// full closed prefix still matches the currently displayed history.
	if len(bars) < len(snapshot) || !slices.Equal(snapshot, bars[:len(snapshot)]) {
		return
	}
	if len(bars) > len(snapshot) {
		var ok bool
		plans, ok = resumeChanPlans(bars, old, plans, snapshot[len(snapshot)-1], snapshot)
		if !ok {
			return
		}
	}
	s.applyChanReplayPlans(plans, bars, analysisBarsHash(bars))
}

func (s *series) applyChanReplayPlans(plans [2]chanPlan, bars []market.Bar, hash uint64) {
	s.plans = plans
	s.planLast = bars[len(bars)-1]
	s.planBars = slices.Clone(bars)
	s.planReady, s.planReplay = true, true
	s.replayPlan.hash = hash
}

func (s *series) clearReplayPlanDetails() {
	s.higher, s.higherAsOf, s.higherInput = chanHigher{}, 0, nil
	s.calibration = chanCalibration{}
	s.breakout, s.breakoutVWAP = chanBreakout{}, chanBreakoutVWAP{}
	s.flow, s.flowReady = market.SpotFlow{}, false
}
