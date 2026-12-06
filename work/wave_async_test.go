package main

import (
	"context"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

func TestWavePendingRequestNotDropped(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	s.wave = &waveSeriesState{busy: true, syncKey: "older-request"}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	bars := append([]market.Bar(nil), a.bars...)
	bars[len(bars)-1].C += 10
	a.syncWaveSeries(ind, s, bars)
	if len(jobs) != 0 {
		t.Fatalf("request while busy should queue, not start concurrent worker; jobs=%d", len(jobs))
	}
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.RawClosed[len(bars)-1].C != bars[len(bars)-1].C {
		t.Fatal("latest request was not retained as pending")
	}
	s.wave.busy = false
	s.wave.syncKey = ""
	a.syncWaveSeries(ind, s, s.wave.pendingRequest.RawClosed)
	if len(jobs) != 1 {
		t.Fatalf("latest request was dropped after older worker completed; want one follow-up worker, got %d", len(jobs))
	}
}

func TestWaveLatestRequestWins(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.syncWaveSeries(ind, s, a.bars)
	if len(jobs) != 1 {
		t.Fatalf("first request should start one worker, got %d", len(jobs))
	}
	latestBars := append([]market.Bar(nil), a.bars...)
	latestBars[len(latestBars)-1].C += 7
	a.syncWaveSeries(ind, s, latestBars)
	latestID := s.wave.pendingRequest.RequestID
	if latestID <= s.wave.activeRequestID {
		t.Fatalf("pending request ID %d must follow active %d", latestID, s.wave.activeRequestID)
	}

	jobs[0]() // The offline feed fails deterministically; its stale error must not commit.
	if len(jobs) != 2 {
		t.Fatalf("completing old worker must launch pending worker, got %d jobs", len(jobs))
	}
	if s.wave.activeRequestID != s.wave.latestRequestID || s.wave.latestRequestID <= latestID || !s.wave.busy {
		t.Fatalf("pending request did not become active: active=%d latest=%d pending=%d busy=%v", s.wave.activeRequestID, s.wave.latestRequestID, latestID, s.wave.busy)
	}
	if s.wave.err != "" {
		t.Fatalf("stale request error was committed: %q", s.wave.err)
	}
}

func TestWaveStaleResultRejected(t *testing.T) {
	a := testApp()
	s := &series{wave: &waveSeriesState{latestRequestID: 2}}
	request := waveAnalysisRequest{RequestID: 1, ChartGeneration: a.gen, ReplayGeneration: a.waveReplayGen}
	key := waveAnalysisKey{Symbol: "BTCUSDT", DataRev: "stale"}
	result := &wave.AnalysisResult{Symbol: "BTCUSDT", DataRevision: "stale"}
	if a.acceptWaveAnalysisResult(s, request, key, result, nil, time.Now()) {
		t.Fatal("stale successful result was accepted")
	}
	if s.wave.hasResult || s.wave.resultRequestID != 0 || a.waveData.analysisLRU.len() != 0 {
		t.Fatal("stale success modified current result or analysis cache")
	}
}

func TestWaveStaleErrorRejected(t *testing.T) {
	a := testApp()
	s := &series{wave: &waveSeriesState{latestRequestID: 3, err: "current"}}
	request := waveAnalysisRequest{RequestID: 2, ChartGeneration: a.gen, ReplayGeneration: a.waveReplayGen}
	if a.acceptWaveAnalysisResult(s, request, waveAnalysisKey{}, nil, context.DeadlineExceeded, time.Now()) {
		t.Fatal("stale error was accepted")
	}
	if s.wave.err != "current" || s.wave.syncKey != "" {
		t.Fatalf("stale error changed state: err=%q syncKey=%q", s.wave.err, s.wave.syncKey)
	}
}

func TestWaveConfigChangedWhileBusy(t *testing.T) {
	a := testApp()
	s := &series{wave: &waveSeriesState{latestRequestID: 4, busy: true, activeRequestID: 3}}
	old := waveAnalysisRequest{RequestID: 3, ConfigHash: "old", ChartGeneration: a.gen, ReplayGeneration: a.waveReplayGen}
	if a.acceptWaveAnalysisResult(s, old, waveAnalysisKey{ConfigHash: old.ConfigHash}, &wave.AnalysisResult{}, nil, time.Now()) {
		t.Fatal("old config result overwrote the latest config")
	}
}

func TestWaveBarRevisionWhileBusy(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	bars := append([]market.Bar(nil), a.bars...)
	a.syncWaveSeries(ind, s, bars)
	bars[len(bars)-1].C += 9
	a.syncWaveSeries(ind, s, bars)
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.RawClosed[len(bars)-1].C != bars[len(bars)-1].C {
		t.Fatal("bar revision while busy did not retain the latest input")
	}
}

func TestWaveReplaySwitchWhileBusy(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.syncWaveSeries(ind, s, a.bars)
	a.waveReplayGen++
	a.replay.active = true
	a.replay.cut = len(a.bars) - 10
	a.syncWaveSeries(ind, s, a.bars[:len(a.bars)-10])
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.ReplayGeneration != a.waveReplayGen {
		t.Fatal("replay switch did not replace the pending request context")
	}
	jobs[0]()
	if len(jobs) != 2 || s.wave.activeRequestID != s.wave.latestRequestID {
		t.Fatalf("old live task did not hand off to replay task: jobs=%d active=%d latest=%d", len(jobs), s.wave.activeRequestID, s.wave.latestRequestID)
	}
}

func TestWaveRecoveryAfterFetchFailure(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.syncWaveSeries(ind, s, a.bars)
	jobs[0]()
	if s.wave.busy || s.wave.err == "" || s.wave.syncKey != "" {
		t.Fatalf("fetch failure did not leave a retryable error state: busy=%v err=%q key=%q", s.wave.busy, s.wave.err, s.wave.syncKey)
	}
	a.syncWaveSeries(ind, s, a.bars)
	if len(jobs) != 2 {
		t.Fatalf("same input could not retry after fetch failure, jobs=%d", len(jobs))
	}
}

func TestWaveSnapshotRejectsStaleResult(t *testing.T) {
	a := testApp()
	s := &series{wave: &waveSeriesState{latestRequestID: 8, snapshotErr: "keep"}}
	request := waveAnalysisRequest{RequestID: 7, ChartGeneration: a.gen, ReplayGeneration: a.waveReplayGen}
	if a.acceptWaveAnalysisResult(s, request, waveAnalysisKey{}, &wave.AnalysisResult{}, nil, time.Now()) {
		t.Fatal("stale result was accepted for snapshot submission")
	}
	if s.wave.snapshot != nil || s.wave.snapshotErr != "keep" {
		t.Fatalf("stale result changed snapshot state: snapshot=%+v err=%q", s.wave.snapshot, s.wave.snapshotErr)
	}
}

func TestWaveRapidSymbolSwitchRejectsOldGeneration(t *testing.T) {
	a := testApp()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.syncWaveSeries(ind, s, a.bars)
	a.symbol = "ETHUSDT"
	a.gen++
	a.cell.gen = a.gen
	a.syncWaveSeries(ind, s, a.bars)
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.Symbol != "ETHUSDT" {
		t.Fatal("new symbol request did not replace the in-flight request")
	}
	jobs[0]()
	if len(jobs) != 2 || s.wave.activeRequestID != s.wave.latestRequestID {
		t.Fatalf("old symbol task did not hand off: jobs=%d active=%d latest=%d", len(jobs), s.wave.activeRequestID, s.wave.latestRequestID)
	}
}

func TestWaveAnalysisStatus(t *testing.T) {
	cases := []struct {
		name  string
		state waveSeriesState
		want  string
	}{
		{"loading", waveSeriesState{busy: true}, "波浪分析加载中"},
		{"stale", waveSeriesState{busy: true, hasResult: true, mtfLoaded: true, latestRequestID: 2, resultRequestID: 1}, "波浪结果等待更新"},
		{"ready", waveSeriesState{hasResult: true, latestRequestID: 2, resultRequestID: 2}, "波浪多周期分析就绪"},
		{"degraded", waveSeriesState{hasLocal: true}, "仅有当前周期分析结果"},
		{"error", waveSeriesState{err: "offline"}, "波浪多周期分析失败，可重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := waveAnalysisStatus(&tc.state); got != tc.want {
				t.Fatalf("status=%q want=%q", got, tc.want)
			}
		})
	}
}
