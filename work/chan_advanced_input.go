package main

import (
	"slices"
	"strings"
	"time"

	"candle/chanlun"
	"candle/market"
	"candle/wave"
)

// Calendar closure is only the historical visibility model. The independent
// exact-row proof must also be present; neither a wall clock nor a watermark
// proves that a particular OHLCV was sealed by its source.
func chanAdvancedClose(scope chanAdvancedScope, b market.Bar) (int64, bool) {
	if scope.Source == "hub" && market.IsListed(scope.Symbol) {
		if market.IsUSStock(scope.Symbol) {
			switch strings.ToLower(b.Session) {
			case "intraday":
			case "pre", "post", "overnight":
				if scope.Session != "eth" { return 0, false }
			default:
				return 0, false
			}
		}
		return chanListedClose(scope.Symbol, scope.Session, scope.Interval, b.T)
	}
	if scope.Source == "" && !market.IsListed(scope.Symbol) && wave.CalendarForSymbol(scope.Symbol) == "24/7" {
		iv, ok := intervalOf(scope.Interval)
		if ok { return barClose(b.T, iv), true }
	}
	return 0, false
}

// Input is the original chronological prefix, never visual candles. Reject
// duplicate/regressing timestamps rather than sorting. Drop an ordinary open
// or future tail; invalid/unknown/unsealed elapsed rows break continuity.
// Offset is relative to the caller's original chart prefix.
func chanAdvancedVerifiedSuffix(scope chanAdvancedScope, rows []market.Bar, cutoff int64, sealed func(market.Bar) bool) ([]market.Bar, []int64, int, string) {
	if cutoff <= 0 || sealed == nil { return nil, nil, 0, "no trusted cutoff or seal" }
	start, end := 0, 0
	reason := ""
	at := make([]int64, 0, len(rows))
	for i, b := range rows {
		if i > 0 && b.T <= rows[i-1].T {
			return nil, nil, 0, "unordered or duplicate bars"
		}
		if b.T >= cutoff { break }
		closeAt, known := chanAdvancedClose(scope, b)
		if known && closeAt > cutoff { break }
		if !known || closeAt <= b.T || !market.ValidVendorClosed(b) || !sealed(b) {
			start, end = i+1, i+1
			at = at[:0]
			reason = "invalid or unsealed historical row"
			continue
		}
		if len(at) > 0 && (closeAt <= at[len(at)-1] || !chanBreakoutAdjacent(scope.Symbol, scope.Session, scope.Source, scope.Interval, rows[i-1], b)) {
			start = i
			at = at[:0]
			reason = "historical gap"
		}
		at = append(at, closeAt)
		end = i+1
	}
	if len(at) < 3 { return nil, nil, 0, "insufficient verified continuous bars" }
	return rows[start:end], at, start, reason
}

// Current admission uses only the already-applied vendor fence. Sources
// without exact row-level evidence (including unwrapped 24/7, other Hub
// intervals and fallback) remain unavailable rather than inventing seals.
// No history request, provider mutation or new subscription is performed.
func (a *application) deriveChanAdvancedRequest(ind *indicator, rows []market.Bar, previous *chanAdvancedRequest) (*chanAdvancedRequest, string) {
	cfg, enabled := chanAdvancedConfigForParams(ind.Params)
	if !enabled { return nil, "Legacy or invalid Advanced configuration" }
	if a.cell == nil || a.share == nil || a.share.key != a.feedKey(a.symbol, a.interval) {
		return nil, "no current feed identity"
	}
	e := a.cell.marketSource
	period, periodOK := market.ParseInterval(a.interval)
	if e == nil || a.share.marketSource.Load() != e || !e.endpointCurrent() ||
		e.source != market.ChartHub || !e.vendorOHLCV || e.vendorSeedPending.Load() ||
		!periodOK || !period.Intraday() || !market.IsListed(a.symbol) {
		return nil, "source has no verified row-level seal"
	}
	if !a.chanDataFresh() || e.lastVendorAt <= 0 {
		return nil, "market history not trusted"
	}
	name, source, basis := a.chanMarketIdentity()
	if source != "hub" || basis == "" || basis == "unverified" { return nil, "unknown adjustment" }
	scope := chanAdvancedScope{
		Cell: a.cell, IndicatorID: ind.ID, Generation: a.gen, ReplayGeneration: a.analysisReplayGen,
		Epoch: e, Replay: a.replay.active, Symbol: a.symbol, Interval: a.interval,
		Scope: name, Source: source, Session: analysisSessionTag(a, a.symbol), Adjustment: basis,
		Provenance: "vendor-exact-seal/historical-close-model",
	}
	// The supplied Legacy closed input is a raw-chart prefix, never a source
	// of seal evidence. Confirm the mapping before computing an offset.
	if len(rows) == 0 || len(rows) > len(a.bars) || !slices.Equal(rows, a.bars[:len(rows)]) {
		return nil, "no raw closed prefix"
	}
	cutoff := min(time.Now().UnixMilli()+a.clock, e.lastVendorAt+a.clock) - 15_000
	if a.replay.active {
		r := &a.replay
		if r.subbed() {
			if r.subCut < 0 || r.subCut >= len(r.sub) || len(a.bars) < 2 {
				return nil, "invalid Replay cursor"
			}
			subScope := scope
			subScope.Interval = r.step
			end, ok := chanAdvancedClose(subScope, r.sub[r.subCut])
			if !ok { return nil, "unknown Replay substep close" }
			cutoff = min(cutoff, end)
			// The displayed substep tail is synthetic, even at the last
			// available sub-bar. Never pass it to the Advanced core.
			rows = rows[:min(len(rows), len(a.bars)-1)]
		} else {
			end, ok := chanAdvancedClose(scope, a.bars[len(a.bars)-1])
			if !ok { return nil, "unknown Replay cursor close" }
			cutoff = min(cutoff, end)
		}
	}
	bars, at, offset, reason := chanAdvancedVerifiedSuffix(scope, rows, cutoff, e.vendorClosed.MatchesSealed)
	if len(bars) == 0 { return nil, reason }
	scope.Offset, scope.DegradedReason = offset, reason
	// Live cutoff is the last proven availability, not a changing wall clock.
	// Replay additionally retains its actual cursor bound in the identity.
	scope.Cutoff = cutoff
	if !scope.Replay { scope.Cutoff = at[len(at)-1] }
	if previous != nil && previous.runtime && previous.key.Scope == scope && previous.config == cfg &&
		slices.Equal(previous.bars, bars) && slices.Equal(previous.at, at) {
		return previous, ""
	}
	r, err := newChanAdvancedRequest(scope, bars, at, cfg)
	if err != nil { return nil, err.Error() }
	r.runtime = true
	return r, ""
}

func (a *application) currentChanAdvancedRequest(id int64, previous *chanAdvancedRequest) (*chanAdvancedRequest, string) {
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.ID == id && ind.Kind == "chan" {
			return a.deriveChanAdvancedRequest(ind, a.chanClosedInput(), previous)
		}
	}
	return nil, "indicator unavailable"
}

// Called from the existing CHAN runtime, not from a new subscription or
// render-time core analysis. Legacy default does not allocate an Advanced state.
func (a *application) syncChanAdvanced(ind *indicator, s *series, rows []market.Bar) {
	if _, enabled := chanAdvancedConfigForParams(ind.Params); !enabled {
		s.invalidateChanAdvanced("Legacy selected")
		return
	}
	if s.advanced == nil { s.advanced = &chanAdvancedState{} }
	st := s.advanced
	r, reason := a.deriveChanAdvancedRequest(ind, rows, st.request)
	if r == nil {
		if st.hasDesired || st.result != nil || st.status != "unavailable" || st.reason != reason {
			st.invalidate(reason)
		}
		return
	}
	a.submitChanAdvanced(s, r)
}

// Future overlay/workspace consumers must use this selector, not a cached
// result directly. Revalidation covers revisions that precede the next sync.
func (a *application) visibleChanAdvanced(ind *indicator, s *series) (*chanlun.AdvancedResult, int, bool) {
	if s == nil || s.chanSeriesState == nil || s.advanced == nil { return nil, 0, false }
	st := s.advanced
	if !st.hasDesired || st.request == nil || !st.request.runtime ||
		!a.chanAdvancedContextCurrent(s, st.desired) || a.cell != st.desired.Scope.Cell {
		return nil, 0, false
	}
	r, _ := a.currentChanAdvancedRequest(ind.ID, st.request)
	if r == nil { return nil, 0, false }
	return st.visible(r.key)
}
