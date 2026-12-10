package main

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
