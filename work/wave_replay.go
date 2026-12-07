package main

import (
	"time"

	"candle/market"
	"candle/wave"
)

// splitWaveClosedBars returns closed raw bars strictly visible up to current replay
// or live wall-clock cutoff, excluding unclosed forming candles or developing sub-step bars.
func (a *application) splitWaveClosedBars() []market.Bar {
	if len(a.bars) == 0 {
		return nil
	}
	if a.replay.active {
		bars := waveConfirmedPrefix(a.bars)
		if a.replay.subbed() {
			r := &a.replay
			b := r.bucket(r.subCut)
			hasNextSubInBucket := r.subCut+1 < len(r.sub) && r.bucket(r.subCut+1) == b
			if hasNextSubInBucket && len(bars) == len(a.bars) {
				return bars[:len(bars)-1]
			}
		}
		return bars
	}
	return a.splitWaveLiveClosedBars(a.bars)
}

func (a *application) splitWaveLiveClosedBars(bars []market.Bar) []market.Bar {
	bars = waveConfirmedPrefix(bars)
	if len(bars) == 0 {
		return nil
	}
	nowMs := time.Now().UnixMilli() + a.clock
	calName := wave.CalendarForSymbol(a.symbol)
	session := waveMarketSessionTag(a, a.symbol)
	last := bars[len(bars)-1]
	if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calName, session, a.interval, time.UnixMilli(last.T)); ok {
		if closeAt.UnixMilli() > nowMs {
			return bars[:len(bars)-1]
		}
		return bars
	}
	closed, _ := splitChanBars(bars, a.interval, nowMs, false)
	return closed
}

func waveConfirmedPrefix(bars []market.Bar) []market.Bar {
	for i, bar := range bars {
		if bar.Finality == market.FinalityProvisional {
			return bars[:i]
		}
	}
	return bars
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
