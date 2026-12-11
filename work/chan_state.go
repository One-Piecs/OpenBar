package main

import (
	"context"
	"candle/chanlun"
	"candle/market"
)

// chanSeriesState contains Chan-only runtime state, allocated on first CHAN use.
// Once allocated, it stays with the series for its existing lifetime.
type chanSeriesState struct {
	advanced *chanAdvancedState // opt-in display-only; never replaces Legacy state
	advancedLinked *chanAdvancedLinkedState // allocated only by explicit refresh
	advancedSettingsOpen bool // structure-page disclosure, view only
	structure                chanChart
	divergenceSignals        []chanlun.DivergenceSignal
	bias                     chanBias
	evidence                 chanConfluence
	higher                   chanHigher
	higherAsOf               int64
	higherInput              *chanSnapshotInput
	forecast                 chanForecast
	forecastDraft            chanForecast
	forecastKey              chanForecastCacheKey
	forecastSnapshot         chanForecastSnapshot
	forecastSnapshotKey      string
	forecastSnapshotIdentity string
	forecastPreferred        string
	forecastReplay           map[string]chanForecastSnapshot
	forecastReplayHistory    map[string][]chanForecastSnapshot
	forecastReplayThrough    int64
	forecastHistory          []chanForecastSnapshot
	forecastJournal []chanForecastSnapshot
	forecastJournalOpen bool
	journalLegacyOpen bool
	journalTechOpen bool
	directionTechOpen bool
	directionBooks []chanDirectionBook
	directionOpen bool
	directionErr string
	directionInputKey string
	validation *chanValidationReport
	validationBusy bool
	validationDetailsOpen bool
	linked chanLinkedState
	scenariosOpen bool
	minuteReview chanJournalMinuteResult
	minuteReviewBusy bool
	forecastHistoryOpen      bool
	structureHistoryOpen     bool
	structureHistoryLimit    int
	forecastSaveErr          string
	breakout                 chanBreakout
	breakoutVWAP             chanBreakoutVWAP
	flow                     market.SpotFlow
	flowReady                bool
	plans                    [2]chanPlan
	planKey                  string
	planScope                string
	chanInputHash            uint64
	chanPrefixHash           uint64
	planBusy                 bool
	planReady                bool
	planLast                 market.Bar
	planBars                 []market.Bar
	planGen                  int
	planOld                  bool
	planReplay               bool
	calibration              chanCalibration
	calibrationCache chanlun.CalibrationCache
}

// chanCellState belongs to a chart cell, not the shared analysis engine.
type chanCellState struct {
	chanWorkCtx context.Context
	chanWorkCancel context.CancelFunc
	chanWorkspacePage chanWorkspacePage // view-only, per chart cell; zero is overview
	chanShort        bool
	chanShowPlan     bool    // false: forward forecast (default); true: frozen trade plan
	chanForecastPick int     // 0: follow forecast direction, 1: long, -1: short
	chanForecastGen  int     // chart gen when chanForecastPick was chosen
}

// ensureChanState preserves the zero-value series contract without allocating
// forecast, plan or history state for unrelated indicators.
func (s *series) ensureChanState() {
	if s.chanSeriesState == nil {
		s.chanSeriesState = &chanSeriesState{}
	}
}

// validateChanPrefix keeps the generic tail-update contract correct after a
// historical correction, including a change older than the previous bar.
func (s *series) validateChanPrefix(bars []market.Bar) {
	if s.chanSeriesState != nil && s.kind == "chan" && s.n > 0 && len(bars) >= s.n {
		if analysisBarsHash(bars[:s.n-1]) != s.chanPrefixHash {
			s.n = 0
		}
	}
}

func (s *chanSeriesState) updateChanStructure(bars []market.Bar, old bool) {
	s.chanInputHash = analysisBarsHash(bars)
	s.chanPrefixHash = analysisBarsHash(bars[:max(0,len(bars)-1)])
	s.structure = analyzeChan(bars, old)
	s.divergenceSignals = chanlun.DivergenceSignals(bars, s.structure)
	s.bias = assessChan(bars, s.structure)
}


// Reuse the native cell's cancellation lifetime. The replay/source epoch
// additionally invalidates work without reopening the underlying chart.
// Lazily allocated only when a CHAN analysis worker actually runs.
func (a *application) chanWorkContext() context.Context {
	if a.chanWorkCtx == nil || a.chanWorkCtx.Err()!=nil {
		// The initial lazy context has no old lifetime to invalidate.
		if a.chanWorkCtx != nil || a.chanWorkCancel != nil {
			a.cancelChanWork()
		}
		parent:=a.ctx
		if parent==nil {parent=context.Background()}
		a.chanWorkCtx,a.chanWorkCancel=context.WithCancel(parent)
	}
	return a.chanWorkCtx
}

func (a *application) cancelChanWork() {
	if a.chanWorkCancel!=nil {a.chanWorkCancel()}
	a.chanWorkCtx,a.chanWorkCancel=nil,nil
	// Ready results are not governed by a worker's cancelled Context.
	// Invalidate only already-allocated Advanced sidecars for this cell.
	for _, s := range a.series {
		s.invalidateChanAdvanced("work cancelled")
	}
}

func (s *series) invalidateChanAdvanced(reason string) {
	if s == nil || s.chanSeriesState == nil { return }
	if s.advanced != nil { s.advanced.invalidate(reason) }
	if s.advancedLinked != nil { s.advancedLinked.invalidate(reason) }
}
