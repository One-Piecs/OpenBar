package main

import (
	"candle/market")

// splitWaveClosedBars returns closed raw bars strictly visible up to current replay
// or live wall-clock cutoff, excluding unclosed forming candles or developing sub-step bars.
func (a *application) splitWaveClosedBars() []market.Bar { return a.analysisClosedBars() }


func (a *application) splitWaveLiveClosedBars(bars []market.Bar) []market.Bar {
	return a.analysisLiveClosedBars(bars)
}


// resetWaveReplayState clears ephemeral replay state when exiting or cutting back replay.
func (a *application) resetWaveReplayState() {
	a.waveReplayGen++
	for _, s := range a.series {
		if s != nil && s.wave != nil {
			s.wave.requestSeq++
			s.wave.latestRequestID = s.wave.requestSeq
			s.wave.resultRequestID = 0
			s.wave.hasResult = false
			s.wave.mtfLoaded = false
			s.wave.pendingRequest = nil
			if s.wave.cancel != nil {
				s.wave.cancel()
				s.wave.cancel = nil
			}
			s.wave.replay = nil
			s.wave.replayHist = nil
			s.wave.replayThru = 0
			s.wave.snapshot = nil
			s.wave.snapshotHist = nil
			s.wave.syncKey = ""
		}
	}
}
