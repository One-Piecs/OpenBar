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

// Replay uses original provider rows, never the chart's developing
// aggregate. The displayed timestamps must still map one-to-one to the
// raw prefix; a history insertion or truncation can invalidate that mapping.
// No future row or future substep is examined to establish closure.
func chanAdvancedReplayPrefix(scope chanAdvancedScope, r *replayState, displayed []market.Bar) ([]market.Bar, int64, string) {
	if r == nil || !r.active || len(displayed) == 0 || len(displayed) > len(r.full) ||
		r.cut != len(displayed)-1 {
		return nil, 0, "invalid Replay cursor"
	}
	raw := r.full[:len(displayed)]
	for i, b := range displayed {
		if b.T != raw[i].T || (i > 0 && b.T <= displayed[i-1].T) {
			return nil, 0, "Replay raw index mapping changed"
		}
	}
	last := raw[len(raw)-1]
	end, ok := chanAdvancedClose(scope, last)
	if !ok { return nil, 0, "unknown Replay cursor close" }
	if !r.subbed() { return raw, end, "" }
	if r.subCut < 0 || r.subCut >= len(r.sub) {
		return nil, 0, "invalid Replay substep cursor"
	}
	sub := r.sub[r.subCut]
	if sub.T < last.T || sub.T >= end {
		return nil, 0, "Replay substep outside main bar"
	}
	mainPeriod, mainOK := market.ParseInterval(scope.Interval)
	subPeriod, subOK := market.ParseInterval(r.step)
	if !mainOK || !subOK || !mainPeriod.Intraday() || !subPeriod.Intraday() || subPeriod.Ms() >= mainPeriod.Ms() {
		return nil, 0, "unknown Replay substep interval"
	}
	subScope := scope
	subScope.Interval = r.step
	subEnd, ok := chanAdvancedClose(subScope, sub)
	if !ok || subEnd <= sub.T || subEnd > end {
		return nil, 0, "unknown Replay substep close"
	}
	// Only use the cursor's time, never its OHLCV. If it reaches the
	// main close, the raw main bar can enter only through the independent
	// exact-seal and availability checks in chanAdvancedVerifiedSuffix.
	return raw, subEnd, ""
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
	// Legacy intentionally treats a historical Replay as fresh even when
	// the live stream is reconnecting. Advanced requires a current trusted
	// backing source for both Replay and live, without changing Legacy.
	if !a.chanDataFresh() || a.loading || a.err != "" || a.stream == reconnecting || e.lastVendorAt <= 0 {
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
	// Live consumes the existing raw closed prefix. Replay has its own
	// authoritative raw backing history: addBars repairs replay.full while
	// the visible historical copy (including a synthetic substep) may lag.
	cutoff := min(time.Now().UnixMilli()+a.clock, e.lastVendorAt+a.clock) - 15_000
	if a.replay.active {
		raw, cursor, reason := chanAdvancedReplayPrefix(scope, &a.replay, a.bars)
		if raw == nil { return nil, reason }
		rows, cutoff = raw, min(cutoff, cursor)
	} else if len(rows) == 0 || len(rows) > len(a.bars) || !slices.Equal(rows, a.bars[:len(rows)]) {
		return nil, "no raw closed prefix"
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
		if s.advancedLinked != nil { s.advancedLinked.invalidate(reason) }
		if st.hasDesired || st.result != nil || st.status != "unavailable" || st.reason != reason {
			st.invalidate(reason)
		}
		return
	}
	// Invalidation only. Neither this path nor the display selector can
	// capture a peer or enqueue its analysis; that is manual-refresh only.
	if s.advancedLinked != nil { a.reconcileChanAdvancedLinked(s, ind.ID, r) }
	a.submitChanAdvanced(s, r)
}

// Future overlay/workspace consumers must use this selector, not a cached
// result directly. Revalidation covers revisions that precede the next sync.
func (a *application) visibleChanAdvanced(ind *indicator, s *series) (*chanlun.AdvancedResult, int, bool) {
	result,key,ok:=a.visibleChanAdvancedKey(ind,s)
	return result,key.Scope.Offset,ok
}

// The same visibility gate, with its rederived full key for raw-index
// presentation. No additional cache or calculation.
func (a *application) visibleChanAdvancedKey(ind *indicator,s *series)(*chanlun.AdvancedResult,chanAdvancedKey,bool){
	if ind==nil||s==nil||s.chanSeriesState==nil||s.advanced==nil {return nil,chanAdvancedKey{},false}
	st:=s.advanced
	if !st.hasDesired||st.request==nil||!st.request.runtime||
		!a.chanAdvancedContextCurrent(s,st.desired)||a.cell!=st.desired.Scope.Cell {
		return nil,chanAdvancedKey{},false
	}
	r,_:=a.currentChanAdvancedRequest(ind.ID,st.request)
	if r==nil{return nil,chanAdvancedKey{},false}
	result,_,ok:=st.visible(r.key)
	if !ok{return nil,chanAdvancedKey{},false}
	return result,r.key,true
}
