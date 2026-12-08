package main

import (
	"context"
	"testing"
	"time"

	"candle/wave"
)

func TestWaveInvalidationReachesBackgroundTabs(t *testing.T) {
	a := testApp()
	defer a.close()
	a.newTab()
	a.newTab()
	first, second, third := a.tabs[0].cells[0], a.tabs[1].cells[0], a.activeCell()
	first.symbol, second.symbol, third.symbol = "US:AAPL", "US:AAPL", "US:MSFT"
	type fixture struct {
		state *waveSeriesState
		ctx context.Context
	}
	attach := func(c *cell) fixture {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		w := &waveSeriesState{
			requestSeq: 7, latestRequestID: 7, resultRequestID: 7,
			syncKey: "previous", cancel: cancel,
			pendingRequest: &waveAnalysisRequest{Symbol: c.symbol},
		}
		c.series = map[int64]*series{1: {wave: w}}
		return fixture{w, ctx}
	}
	hiddenA, hiddenB, unrelated := attach(first), attach(second), attach(third)
	a.invalidateWaveInputs("US:AAPL", "1h")
	for _, f := range []fixture{hiddenA, hiddenB} {
		if f.ctx.Err() == nil || f.state.cancel != nil || f.state.pendingRequest != nil ||
			f.state.latestRequestID != 8 || f.state.resultRequestID != 0 || f.state.syncKey != "" {
			t.Fatal("background Wave request was not revoked")
		}
	}
	if unrelated.ctx.Err() != nil || unrelated.state.latestRequestID != 7 ||
		unrelated.state.pendingRequest == nil || a.activeCell() != third || a.cell != third {
		t.Fatal("unrelated active cell changed")
	}
}

func TestParkRejectsAlreadyQueuedWaveCompletion(t *testing.T) {
	a := testApp()
	defer a.close()
	a.newTab()
	hidden := a.tabs[0].cells[0]
	w := &waveSeriesState{requestSeq: 7, latestRequestID: 7}
	s := &series{wave: w}
	hidden.series = map[int64]*series{1: s}
	req := waveAnalysisRequest{RequestID: 7, IndicatorID: 1,
		ChartGeneration: hidden.gen, ReplayGeneration: hidden.waveReplayGen,
		Symbol: hidden.symbol, Interval: hidden.interval,
		InputEpoch: a.waveData.symbolEpoch(hidden.symbol)}
	a.on(hidden, func() {
		a.park()
		if a.acceptWaveAnalysisResult(s, req, waveAnalysisKey{}, &wave.AnalysisResult{}, nil, time.Now()) {
			t.Fatal("parked tab accepted revoked request")
		}
	})
	if w.latestRequestID != 8 || w.hasResult || hidden.share != nil {
		t.Fatal("parked tab retained live request")
	}
}
