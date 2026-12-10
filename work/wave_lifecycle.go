package main

import "candle/market"

func (a *application) cancelCellWaveRequests() {
	for _, s := range a.series {
		if s == nil {
			continue
		}
		s.pineWaveBusy = false
		if s.wave != nil {
			s.wave.pendingRequest = nil
			if s.wave.cancel != nil {
				s.wave.cancel()
				s.wave.cancel = nil
			}
		}
	}
}

func (a *application) invalidateWaveInputs(symbol, interval string) {
	if a.waveData == nil {
		return
	}
	a.waveData.invalidateInterval(symbol, interval)
	for _, cl := range a.cells {
		if cl == nil {
			continue
		}
		for _, s := range cl.series {
			if s == nil || s.wave == nil {
				continue
			}
			matches := cl.symbol == symbol ||
				s.wave.localResult.Symbol == symbol ||
				s.wave.result.Symbol == symbol ||
				(s.wave.pendingRequest != nil && s.wave.pendingRequest.Symbol == symbol)
			if !matches {
				continue
			}
			s.wave.requestSeq++
			s.wave.latestRequestID = s.wave.requestSeq
			s.wave.resultRequestID = 0
			s.wave.syncKey = ""
			if s.wave.cancel != nil {
				s.wave.cancel()
				s.wave.cancel = nil
			}
		}
	}
}

// analysisInputStamp is a pre-merge fingerprint, not an owned candle slice.
// Keep the same eligibility, timing and replay invalidation policy as addBars.
type analysisInputStamp struct {
	tracked bool
	replay bool
	count int
	hash uint64
}

func (a *application) captureAnalysisInput() analysisInputStamp {
	stamp := analysisInputStamp{
		tracked: (a.interval == "1h" || a.interval == "1d") && a.waveData != nil,
		replay: a.replay.active,
	}
	if !stamp.tracked {
		return stamp
	}
	bars := a.analysisInputBars(stamp.replay)
	stamp.count, stamp.hash = len(bars), analysisBarsHash(bars)
	return stamp
}

func (a *application) finishAnalysisInput(stamp analysisInputStamp) {
	if !stamp.tracked {
		return
	}
	bars := a.analysisInputBars(stamp.replay)
	if len(bars) == stamp.count && analysisBarsHash(bars) == stamp.hash {
		return
	}
	if stamp.replay {
		a.waveData.invalidateInterval(a.symbol, a.interval)
	} else {
		a.invalidateWaveInputs(a.symbol, a.interval)
	}
}

// analysisInputBars follows exactly one closure path, including full replay
// history for the shared cache invalidation fingerprint.
func (a *application) analysisInputBars(replaying bool) []market.Bar {
	if replaying {
		return a.analysisLiveClosedBars(a.replay.full)
	}
	return a.analysisClosedBars()
}
