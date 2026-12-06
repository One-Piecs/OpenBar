package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

type gatedWaveFeed struct {
	calls atomic.Int32
	fn    func(ctx context.Context, symbol, interval string, end int64, limit int) ([]market.Bar, error)
}

func (f *gatedWaveFeed) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]market.Bar, error) {
	f.calls.Add(1)
	if f.fn != nil {
		return f.fn(ctx, symbol, interval, end, limit)
	}
	return fakeBars(max(300, limit), 86_400_000), nil
}
func (*gatedWaveFeed) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	return nil
}
func (*gatedWaveFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) { return nil, nil }
func (*gatedWaveFeed) Watch(context.Context, []string, func(market.Ticker)) error  { return nil }

func makeClosedMarketBars(n int, stepMs int64, shiftPrice float64) []market.Bar {
	bars := fakeBars(n, stepMs)
	endAnchor := time.Now().Add(-4*time.Hour).UnixMilli()/stepMs*stepMs - int64(stepMs)
	shift := endAnchor - bars[len(bars)-1].T
	for i := range bars {
		bars[i].T += shift
		bars[i].O += shiftPrice
		bars[i].H += shiftPrice
		bars[i].L += shiftPrice
		bars[i].C += shiftPrice
	}
	return bars
}

func TestWavePendingRequestNotDropped(t *testing.T) {
	a := testApp()
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	bars1 := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars1)
	if len(jobs) != 1 || !s.wave.busy {
		t.Fatalf("first request should start one worker, jobs=%d busy=%v", len(jobs), s.wave.busy)
	}
	bars2 := append([]market.Bar(nil), bars1...)
	bars2[len(bars2)-1].C += 25
	a.syncWaveSeries(ind, s, bars2)
	if len(jobs) != 1 {
		t.Fatalf("request while busy should queue instead of launching concurrent worker; jobs=%d", len(jobs))
	}
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.RawClosed[len(bars2)-1].C != bars2[len(bars2)-1].C {
		t.Fatal("latest request was not retained as pending")
	}

	// Execute first worker; completion must hand off automatically to the pending latest request.
	jobs[0]()
	if len(jobs) != 2 {
		t.Fatalf("latest request was dropped after older worker completed; want 2 jobs, got %d", len(jobs))
	}
	jobs[1]()
	if s.wave.busy || !s.wave.hasResult || s.wave.resultRequestID != s.wave.latestRequestID {
		t.Fatalf("pending handoff did not commit latest result: busy=%v hasResult=%v req=%d/%d",
			s.wave.busy, s.wave.hasResult, s.wave.resultRequestID, s.wave.latestRequestID)
	}
}

func TestWaveLatestRequestWins(t *testing.T) {
	a := testApp()
	firstDaily := makeClosedMarketBars(300, 86_400_000, 0)
	secondDaily := makeClosedMarketBars(300, 86_400_000, 500)
	var callNum atomic.Int32
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if callNum.Add(1) <= 2 {
				return firstDaily, nil
			}
			if iv == "1d" {
				return secondDaily, nil
			}
			return makeClosedMarketBars(240, 3_600_000, 500), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	bars1 := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars1)
	firstID := s.wave.activeRequestID

	bars2 := makeClosedMarketBars(240, 3_600_000, 500)
	a.syncWaveSeries(ind, s, bars2)
	secondID := s.wave.pendingRequest.RequestID
	if secondID <= firstID {
		t.Fatalf("pending request ID %d must follow active %d", secondID, firstID)
	}

	// Older succeeding worker finishes: its result must be rejected and replaced by pending worker.
	jobs[0]()
	if len(jobs) != 2 {
		t.Fatalf("completing old worker must launch pending worker, got %d jobs", len(jobs))
	}
	if s.wave.hasResult || s.wave.resultRequestID == firstID {
		t.Fatalf("stale successful worker overwrote result before latest ran: resID=%d", s.wave.resultRequestID)
	}
	jobs[1]()
	if !s.wave.hasResult || s.wave.resultRequestID != s.wave.latestRequestID {
		t.Fatalf("latest request did not win: hasResult=%v resID=%d latest=%d", s.wave.hasResult, s.wave.resultRequestID, s.wave.latestRequestID)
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
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	bars := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars)
	// Switch preset from Standard (0) to Macro (2) while first request is busy.
	ind.Params[0] = 2
	a.syncWaveSeries(ind, s, bars)
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.Config.Preset != wave.PresetMacro {
		t.Fatalf("config change while busy did not queue Macro request: %+v", s.wave.pendingRequest)
	}
	jobs[0]()
	if s.wave.hasResult {
		t.Fatal("old Standard worker result was accepted after config switched to Macro")
	}
	if len(jobs) != 2 {
		t.Fatalf("expected follow-up Macro worker, jobs=%d", len(jobs))
	}
	jobs[1]()
	if !s.wave.hasResult || s.wave.result.MinGap != wave.ConfigForPreset(wave.PresetMacro).MinGap ||
		s.wave.result.Factors[wave.Degree1H] != wave.ConfigForPreset(wave.PresetMacro).Factor(wave.Degree1H) {
		t.Fatalf("Macro config did not take effect: %+v", s.wave.result.Factors)
	}
}

func TestWaveBarRevisionWhileBusy(t *testing.T) {
	a := testApp()
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	bars := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars)
	bars2 := append([]market.Bar(nil), bars...)
	bars2[len(bars2)-1].C += 9
	a.syncWaveSeries(ind, s, bars2)
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.RawClosed[len(bars2)-1].C != bars2[len(bars2)-1].C {
		t.Fatal("bar revision while busy did not retain the latest input")
	}
	jobs[0]()
	if len(jobs) != 2 {
		t.Fatalf("expected follow-up job after bar revision, got %d", len(jobs))
	}
	jobs[1]()
	if !s.wave.hasResult || s.wave.resultRequestID != s.wave.latestRequestID {
		t.Fatal("revised bar request did not commit")
	}
}

func TestWaveReplaySwitchWhileBusy(t *testing.T) {
	a := testApp()
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	a.series[ind.ID] = s
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	bars := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars)

	// Invoke the real replay reset path while worker 0 is busy.
	a.resetWaveReplayState()
	if !s.wave.busy {
		t.Fatal("resetWaveReplayState must preserve busy guard until in-flight worker finishes")
	}
	a.replay.active = true
	a.replay.cut = len(bars) - 10
	a.syncWaveSeries(ind, s, bars[:len(bars)-10])
	if s.wave.pendingRequest == nil || s.wave.pendingRequest.ReplayGeneration != a.waveReplayGen {
		t.Fatal("replay switch did not replace the pending request context")
	}
	jobs[0]()
	if len(jobs) != 2 || s.wave.activeRequestID != s.wave.latestRequestID {
		t.Fatalf("old live task did not hand off to replay task: jobs=%d active=%d latest=%d", len(jobs), s.wave.activeRequestID, s.wave.latestRequestID)
	}
	if s.wave.hasResult {
		t.Fatal("old live worker committed result across replay generation boundary")
	}
	jobs[1]()
	if !s.wave.hasResult || s.wave.resultRequestID != s.wave.latestRequestID {
		t.Fatal("replay task did not commit")
	}
}

func TestWaveRecoveryAfterFetchFailure(t *testing.T) {
	a := testApp()
	var fail atomic.Bool
	fail.Store(true)
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if fail.Load() {
				return nil, errors.New("upstream 503")
			}
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	bars := makeClosedMarketBars(240, 3_600_000, 0)
	a.syncWaveSeries(ind, s, bars)
	jobs[0]()
	if s.wave.busy || s.wave.err == "" || s.wave.syncKey != "" {
		t.Fatalf("fetch failure did not leave a retryable error state: busy=%v err=%q key=%q", s.wave.busy, s.wave.err, s.wave.syncKey)
	}
	fail.Store(false)
	a.waveData.invalidateSymbol(a.symbol) // clear failure backoff to exercise immediate retry
	a.syncWaveSeries(ind, s, bars)
	if len(jobs) != 2 {
		t.Fatalf("same input could not retry after fetch failure, jobs=%d", len(jobs))
	}
	jobs[1]()
	if !s.wave.hasResult || s.wave.err != "" || waveAnalysisStatus(s.wave) != "波浪多周期分析就绪" {
		t.Fatalf("retry did not recover to Ready: hasResult=%v err=%q status=%q", s.wave.hasResult, s.wave.err, waveAnalysisStatus(s.wave))
	}
}

func TestWaveSnapshotRejectsStaleResult(t *testing.T) {
	dir := t.TempDir()
	a := testAppFrom(defaultSettings())
	a.file = filepath.Join(dir, "settings.json")
	defer a.close()
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	bars := makeClosedMarketBars(240, 3_600_000, 0)
	a.bars = bars
	s := a.seriesFor(ind)
	if s.wave == nil || s.wave.snapshot == nil {
		t.Fatal("expected initial snapshot from closed bars")
	}
	snapBefore := *s.wave.snapshot

	// Attempt to accept a stale MTF result with older RequestID and call syncWaveSnapshot.
	staleReq := waveAnalysisRequest{
		RequestID:        s.wave.latestRequestID - 1,
		IndicatorID:      ind.ID,
		ChartGeneration:  a.gen,
		ReplayGeneration: a.waveReplayGen,
		Symbol:           a.symbol,
		Interval:         a.interval,
	}
	staleRes := &wave.AnalysisResult{Symbol: a.symbol, HighestLevel: wave.Degree1D}
	if a.acceptWaveAnalysisResult(s, staleReq, waveAnalysisKey{}, staleRes, nil, time.Now()) {
		t.Fatal("stale result was accepted for snapshot submission")
	}
	a.syncWaveSnapshot(s, ind, bars, time.Now())
	if s.wave.snapshot.AsOf != snapBefore.AsOf || s.wave.snapshot.DefensePrice != snapBefore.DefensePrice {
		t.Fatalf("stale result altered snapshot: before=%+v after=%+v", snapBefore, s.wave.snapshot)
	}
}

func TestWaveRapidSymbolSwitch(t *testing.T) {
	a := testApp()
	a.waveFeed = func(string) market.Feed {
		return &gatedWaveFeed{fn: func(_ context.Context, _, iv string, _ int64, _ int) ([]market.Bar, error) {
			if iv == "1d" {
				return makeClosedMarketBars(300, 86_400_000, 0), nil
			}
			return makeClosedMarketBars(240, 3_600_000, 0), nil
		}}
	}
	indKind, _ := kindOf("wave")
	a.addIndicator(indKind)
	ind := a.findIndicatorByKind("wave")
	s := &series{}
	a.series[ind.ID] = s
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }

	bars := makeClosedMarketBars(240, 3_600_000, 0)
	// Start symbol A (BTCUSDT).
	a.syncWaveSeries(ind, s, bars)
	// Rapidly switch A -> B (ETHUSDT) -> C (SOLUSDT) while A is busy.
	a.symbol = "ETHUSDT"
	a.cell.symbol = "ETHUSDT"
	a.gen++
	a.cell.gen = a.gen
	a.syncWaveSeries(ind, s, bars)

	a.symbol = "SOLUSDT"
	a.cell.symbol = "SOLUSDT"
	a.gen++
	a.cell.gen = a.gen
	a.syncWaveSeries(ind, s, bars)

	if s.wave.pendingRequest == nil || s.wave.pendingRequest.Symbol != "SOLUSDT" {
		t.Fatalf("rapid switch A->B->C did not keep newest symbol SOLUSDT pending: %+v", s.wave.pendingRequest)
	}
	jobs[0]() // finish A
	if s.wave.hasResult {
		t.Fatal("symbol A result committed after switch to C")
	}
	if len(jobs) != 2 {
		t.Fatalf("expected exactly one pending job for SOLUSDT, got %d", len(jobs))
	}
	jobs[1]() // finish C
	if !s.wave.hasResult || s.wave.result.Symbol != "SOLUSDT" {
		t.Fatalf("expected final result for SOLUSDT, got %q (hasResult=%v)", s.wave.result.Symbol, s.wave.hasResult)
	}
}

func TestWaveAnalysisStatus(t *testing.T) {
	cases := []struct {
		name  string
		state waveSeriesState
		want  string
	}{
		{"loading", waveSeriesState{busy: true}, "波浪分析加载中"},
		{"stale-busy", waveSeriesState{busy: true, hasResult: true, mtfLoaded: true, latestRequestID: 2, resultRequestID: 1}, "波浪结果等待更新"},
		{"stale-idle", waveSeriesState{hasResult: true, latestRequestID: 2, resultRequestID: 1}, "波浪结果已过期"},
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
