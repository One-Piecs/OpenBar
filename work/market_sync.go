package main

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"candle/market"
)

// marketQuoteAccepts compares exchange event times where both providers
// expose them. Legacy untimed fallback quotes retain upstream behavior.
func marketQuoteAccepts(current, incoming market.Ticker) bool {
	if incoming.ExchangeTime == 0 {
		return true // keep legacy feed behavior, including negative futures prices
	}
	return incoming.Last > 0 &&
		(current.ExchangeTime == 0 || incoming.ExchangeTime >= current.ExchangeTime)
}

// An untimed fallback cannot establish the active US overnight price.
// Protect only a recent valid overnight observation, not stale quotes
// indefinitely. A timestamped same-session fallback may still recover.
// Use the existing two-minute quote freshness bound and session calendar.
func marketOvernightFallbackBlocked(current, incoming market.Ticker, now int64) bool {
	if current.Symbol == "" || current.Symbol != incoming.Symbol || !market.IsUSStock(current.Symbol) ||
		!strings.EqualFold(current.HubSession, "overnight") || current.ExchangeTime <= 0 ||
		current.ExchangeTime < now-120_000 || current.ExchangeTime > now+2_000 ||
		current.Last <= 0 || math.IsNaN(current.Last) || math.IsInf(current.Last, 0) {
		return false
	}
	if !market.IsUSOvernightTime(time.UnixMilli(current.ExchangeTime)) ||
		!market.IsUSOvernightTime(time.UnixMilli(now)) {
		return false
	}
	return incoming.ExchangeTime <= 0 || !strings.EqualFold(incoming.HubSession, "overnight")
}

// applyMarketQuotes is called on the UI thread. Keep the price, extended
// session state and alert input on the same accepted quote revision.
func (a *application) applyMarketQuotes(batch map[string]market.Ticker) {
	a.mergeMarketQuotes(batch, true)
}

// Recovery and live events share the same coalescing mailbox. The newest
// event's provenance travels with it, so a snapshot is not replayed as an alert.
func (a *application) applyMarketQuoteEvents(batch map[string]market.Ticker, recovered map[string]bool) {
	for id, t := range batch {
		a.mergeMarketQuotes(map[string]market.Ticker{id: t}, !recovered[id])
	}
	a.refreshWatch()
	for _, cl := range a.cells {
		if _, ok := batch[cl.symbol]; ok {
			cl.repaintData()
		}
	}
	a.publishUI()
}

func (a *application) mergeMarketQuotes(batch map[string]market.Ticker, notify bool) {
	now := time.Now()
	for _, t := range batch {
		previous := a.quotes[t.Symbol]
		if !a.set.HubOff && marketOvernightFallbackBlocked(previous, t, now.UnixMilli()) {
			if market.MarketTraceEnabled(t.Symbol, "") {
				market.TraceMarket(market.MarketTraceRecord{Kind: "quote_rejected", Symbol: t.Symbol, At: now.UnixMilli(), EventAt: t.ExchangeTime, Price: t.Last, Session: t.HubSession, Reason: "overnight_fallback_unverified"})
			}
			continue
		}
		if !marketQuoteAccepts(previous, t) {
			continue
		}
		a.quotes[t.Symbol] = t
		if market.MarketTraceEnabled(t.Symbol, "") && (previous.Last != t.Last || previous.ExchangeTime != t.ExchangeTime) {
			market.TraceMarket(market.MarketTraceRecord{Kind: "quote_applied", Symbol: t.Symbol, At: now.UnixMilli(), EventAt: t.ExchangeTime, Price: t.Last, Session: t.HubSession, Recovered: !notify})
		}
		if t.HubSession != "" && (t.ExchangeTime != previous.ExchangeTime || t.Last != previous.Last) {
			a.requestQuoteCandleRecovery(t, now.UnixMilli())
		}
		if t.ExtKnown {
			if t.Ext != nil {
				a.ext[t.Symbol] = extState{q: *t.Ext, ok: true, asked: now}
			} else {
				a.ext[t.Symbol] = extState{asked: now}
			}
		}
		// A reference-only enrichment keeps the same exchange time and
		// last price. It must not replay a price alert.
		if notify && (t.ExchangeTime == 0 || previous.ExchangeTime != t.ExchangeTime || previous.Last != t.Last) {
			a.onPrice(t.Symbol, t.Last)
		}
	}
}

// One pending UI task per subscription group. The latest accepted quote stays
// outside the UI queue until it is consumed, even while the window is hidden.
type marketQuoteMailbox struct {
	mu        sync.Mutex
	pending   map[string]market.Ticker
	recovered map[string]bool
	scheduled bool
}

func (m *marketQuoteMailbox) offer(t market.Ticker) bool {
	return m.offerEvent(t, false)
}

func (m *marketQuoteMailbox) offerEvent(t market.Ticker, recovered bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending == nil {
		m.pending = make(map[string]market.Ticker)
		m.recovered = make(map[string]bool)
	}
	if marketOvernightFallbackBlocked(m.pending[t.Symbol], t, time.Now().UnixMilli()) || !marketQuoteAccepts(m.pending[t.Symbol], t) {
		return false
	}
	m.pending[t.Symbol] = t
	m.recovered[t.Symbol] = recovered
	if m.scheduled {
		return false
	}
	m.scheduled = true
	return true
}

func (m *marketQuoteMailbox) drain() map[string]market.Ticker {
	batch, _ := m.drainEvents()
	return batch
}

func (m *marketQuoteMailbox) drainEvents() (map[string]market.Ticker, map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	batch, recovered := m.pending, m.recovered
	m.pending, m.recovered, m.scheduled = nil, nil, false
	return batch, recovered
}

type marketSyncState struct {
	watchEpoch        uint64
	lastRecovery      time.Time
	lastChartRecovery time.Time
	recovering        bool
	cancel            context.CancelFunc
}

func (s *marketSyncState) advanceWatch() {
	s.watchEpoch++
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = nil
	s.recovering = false
	s.lastRecovery = time.Time{}
	s.lastChartRecovery = time.Time{}
}

// A recovery snapshot must not replace a concurrently applied quote at
// the same exchange timestamp, or an untimed fallback received after cut.
func marketRecoveryQuoteAccepts(cut, current, incoming market.Ticker) bool {
	if incoming.ExchangeTime <= 0 || !marketQuoteAccepts(current, incoming) {
		return false
	}
	if current == cut {
		return true
	}
	return current.ExchangeTime > 0 && incoming.ExchangeTime > current.ExchangeTime
}

// Called on the UI thread on focus/show/restore. Recovery snapshots update
// display state but are not replayed as real-time alert events.
func (a *application) resumeMarketQuotes() {
	a.resumeMarketQuotesForWindow(marketResumeEvent{})
}

func (a *application) resumeMarketQuotesForWindow(event marketResumeEvent) {
	state := &a.marketSync
	if a.set.HubOff {
		return
	}
	if time.Since(state.lastChartRecovery) >= 3*time.Second {
		state.lastChartRecovery = time.Now()
		for _, f := range a.feeds {
			a.queueMarketResume(f, event)
		}
	}
	if state.recovering || time.Since(state.lastRecovery) < 3*time.Second {
		return
	}
	type request struct {
		feed    market.RecoveringQuoteFeed
		symbols []string
	}
	var requests []request
	list := a.quotedSymbols()
	// Active chart first; the remaining watchlist shares batched requests.
	if i := slices.Index(list, a.symbol); i > 0 {
		list = slices.Clone(list)
		list[0], list[i] = list[i], list[0]
	}
	for _, group := range byFeed(list) {
		if feed, ok := a.feedOf(group[0]).(market.RecoveringQuoteFeed); ok {
			for start := 0; start < len(group); start += 50 {
				requests = append(requests, request{feed, slices.Clone(group[start:min(start+50, len(group))])})
			}
		}
	}
	if len(requests) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	state.cancel = cancel
	state.recovering, state.lastRecovery = true, time.Now()
	epoch := state.watchEpoch
	cut := make(map[string]market.Ticker, len(list))
	for _, symbol := range list {
		cut[symbol] = a.quotes[symbol]
	}
	a.spawn(func() {
		defer cancel()
		var workers sync.WaitGroup
		jobs := make(chan request, len(requests))
		for _, req := range requests {
			jobs <- req
		}
		close(jobs)
		for range min(3, len(requests)) {
			workers.Go(func() {
				for req := range jobs {
					if ctx.Err() != nil {
						return
					}
					rows, _ := req.feed.FreshQuotes(ctx, req.symbols)
					if len(rows) == 0 {
						continue
					}
					// Commit partial successes as soon as each batch completes.
					// Another focus event or watch replacement cannot be
					// cleared by a stale completion callback.
					a.post(func() {
						if epoch != state.watchEpoch || a.set.HubOff {
							return
						}
						got := make(map[string]market.Ticker, len(rows))
						for _, row := range rows {
							if marketRecoveryQuoteAccepts(cut[row.Symbol], a.quotes[row.Symbol], row) {
								got[row.Symbol] = row
							}
						}
						a.mergeMarketQuotes(got, false)
					})
				}
			})
		}
		workers.Wait()
		a.post(func() {
			if epoch != state.watchEpoch {
				return
			}
			state.recovering = false
			state.cancel = nil
		})
	})
}

// marketLinePrice selects the live price independently of OHLCV. Historical
// replay, synthetic bricks and regular-only charts keep their own price basis.
func (a *application) marketLinePrice(last market.Bar) float64 {
	if a.set.HubOff || !market.HubSupportsSymbol(a.symbol) || a.marketSourceDegraded() || a.replay.active || a.replay.picking || a.set.Chart.Type == "renko" {
		return last.C
	}
	q := a.quotes[a.symbol]
	if q.ExchangeTime <= 0 || q.ExchangeTime < last.T || q.Last <= 0 || math.IsNaN(q.Last) || math.IsInf(q.Last, 0) {
		return last.C
	}
	if market.IsUSStock(a.symbol) && !a.eth() && (q.Ext != nil || (q.HubSession != "" && !strings.EqualFold(q.HubSession, "intraday"))) {
		return last.C // extended quote has its own label in RTH / daily
	}
	return q.Last
}

// The preview store is independent of the UI queue and shared across cells.
// At most one redraw request per shared feed can be pending.
func (a *application) publishCandlePreview(ctx context.Context, f *sharedFeed, interval string, p market.CandlePricePreview) {
	if ctx.Err() != nil {
		return
	}
	if p.At == 0 {
		f.pricePreview.Store(nil)
	} else {
		for {
			old := f.pricePreview.Load()
			if old != nil && p.At < old.At {
				return
			}
			if f.pricePreview.CompareAndSwap(old, &p) {
				break
			}
		}
		now := time.Now().UnixMilli()
		if epoch := f.marketSource.Load(); epoch != nil && epoch.source == market.ChartHub {
			epoch.candles.observe(p, now)
			if epoch.vendorOHLCV {
				epoch.vendorActivity.Store(now)
			}
		}
		f.requestPreviewRecovery(interval, now)
	}
	if f.previewPaintPending.CompareAndSwap(false, true) {
		a.postStream("", nil, func() {
			f.previewPaintPending.Store(false)
			if ctx.Err() != nil || a.feeds[f.key] != f {
				return
			}
			if epoch := f.marketSource.Load(); epoch != nil && epoch.source == market.ChartHub {
				a.each(f, func() {
					if a.cell.marketSource == epoch {
						epoch.candles.cover(a.live())
						a.cell.repaintData()
					}
				})
			}
		})
	}
}

// previewCandle returns a display copy of an existing forming bar. A quote
// is not a trade tape: neither volume nor Open is inferred. A missing bucket
// remains missing until the candle stream/authoritative pull supplies it.
func validCandlePreview(last market.Bar, p market.CandlePricePreview, ivMs, now int64) bool {
	return p.T == last.T && p.At >= last.T && p.At < last.T+ivMs &&
		now < last.T+ivMs && p.At >= now-120_000 && p.At <= now+2_000 &&
		p.Price > 0 && !math.IsNaN(p.Price) && !math.IsInf(p.Price, 0) &&
		(last.Session == "" || strings.EqualFold(last.Session, p.Session))
}

func previewCandle(last market.Bar, p market.CandlePricePreview, ivMs, now int64) (market.Bar, bool) {
	if !validCandlePreview(last, p, ivMs, now) || p.Price == last.C {
		return last, false
	}
	last.C = p.Price
	last.H, last.L = max(last.H, p.Price), min(last.L, p.Price)
	return last, true
}

// A quote can preview an existing forming bucket, not establish a missing
// candle, opening price, volume, or confirmed trade history.
func quoteCandlePreview(last market.Bar, q market.Ticker, ivMs, now int64, eth bool) (market.CandlePricePreview, bool) {
	if q.HubSession == "" || q.ExchangeTime <= 0 || q.Last <= 0 || math.IsNaN(q.Last) || math.IsInf(q.Last, 0) ||
		q.ExchangeTime < last.T || q.ExchangeTime >= last.T+ivMs || now >= last.T+ivMs ||
		q.ExchangeTime < now-120_000 || q.ExchangeTime > now+2_000 {
		return market.CandlePricePreview{}, false
	}
	var session market.Session
	switch strings.ToLower(q.HubSession) {
	case "intraday":
		session = market.SessionRegular
	case "pre":
		session = market.SessionPre
	case "post":
		session = market.SessionPost
	case "overnight":
		session = market.SessionOvernight
	default:
		return market.CandlePricePreview{}, false
	}
	if !eth && session != market.SessionRegular {
		return market.CandlePricePreview{}, false
	}
	if last.Session != "" {
		if !strings.EqualFold(last.Session, q.HubSession) {
			return market.CandlePricePreview{}, false
		}
	} else if market.USSession(last.T) != session {
		return market.CandlePricePreview{}, false
	}
	at, clock := time.UnixMilli(q.ExchangeTime), time.UnixMilli(now)
	if session == market.SessionOvernight {
		if !market.IsUSOvernightTime(at) || !market.IsUSOvernightTime(clock) {
			return market.CandlePricePreview{}, false
		}
	} else if market.IsUSMaintenancePause(clock) || market.USSession(now) != session {
		// Explicit post-session labels can cover a half-day early close.
		if market.IsUSMaintenancePause(clock) || session != market.SessionPost || !strings.EqualFold(last.Session, "post") || market.USSession(now) != market.SessionRegular {
			return market.CandlePricePreview{}, false
		}
	}
	return market.CandlePricePreview{T: last.T, At: q.ExchangeTime, Price: q.Last, Session: q.HubSession}, true
}

func (a *application) marketPreviewBars(bars []market.Bar, now int64) ([]market.Bar, bool) {
	if len(bars) == 0 || a.share == nil || a.set.HubOff || a.replay.active || a.replay.picking ||
		a.intervalMs() >= 86_400_000 ||
		a.set.Chart.Type == "renko" || a.set.Chart.Type == "heikin" {
		return bars, false
	}
	epoch := a.share.marketSource.Load()
	if epoch == nil || epoch.source != market.ChartHub || a.cell.marketSource != epoch || !epoch.endpointCurrent() {
		return bars, false
	}
	last := bars[len(bars)-1]
	if epoch.vendorOHLCV {
		// The complete Hub aggregate is a display observation; canonical
		// OHLCV and formal analysis remain on vendor rows.
		// Pending bootstrap gates formal analysis, not a valid live
		// observation. It stays visibly provisional until verification.
		frame := epoch.vendorForming.Load()
		out, changed, reason := marketVendorVisualBars(bars, frame, a.share.closedThrough, epoch.vendorTailChangedAt, a.intervalMs(), now, market.IsUSStock(a.symbol) && a.eth())
		// A dedicated Hub preview comes from the same candle subscription
		// and has already passed the Hub's trade-time/calendar fence. It is
		// not the independent watchlist quote. Advance only an existing
		// eligible bucket, and only when it is strictly newer than both
		// the changed vendor cut and the latest forming-frame receipt.
		// Never infer O/V, create a bucket or mutate authoritative rows.
		pricePreview := a.share.pricePreview.Load()
		if market.IsUSStock(a.symbol) {
			if b, ok := marketVendorPricePreview(out[len(out)-1], frame, pricePreview, a.share.closedThrough, epoch.vendorTailChangedAt, a.intervalMs(), now, a.eth()); ok {
				if !changed {
					out = slices.Clone(out)
				}
				out[len(out)-1] = b
				changed = true
			}
		}
		if market.MarketTraceEnabled(a.symbol, a.interval) {
			base, visual := last, out[len(out)-1]
			q := a.quotes[a.symbol]
			market.TraceMarket(market.MarketTraceRecord{Kind: "projection", Symbol: a.symbol, Period: a.interval, Now: now, EventAt: q.ExchangeTime, Price: q.Last, Session: q.HubSession, Bar: &base, Visual: &visual, Frame: frame, Preview: pricePreview, ClosedThrough: a.share.closedThrough, VerifiedAt: epoch.vendorTailChangedAt, ETH: a.eth(), Changed: changed, Reason: reason})
		}
		return out, changed
	}
	if !market.IsUSStock(a.symbol) || last.T <= a.share.closedThrough {
		return bars, false
	}
	q := a.quotes[a.symbol]
	p := a.share.pricePreview.Load()
	// Compare timestamps only after checking the observation's eligibility.
	// A later quote from a different session or a future/old bucket cannot
	// veto a valid preview. An invalid dedicated preview cannot veto a quote.
	if p != nil && (!validCandlePreview(last, *p, a.intervalMs(), now) ||
		(!a.eth() && !strings.EqualFold(p.Session, "intraday"))) {
		p = nil
	}
	if candidate, ok := quoteCandlePreview(last, q, a.intervalMs(), now, a.eth()); ok && (p == nil || candidate.At >= p.At) {
		p = &candidate
	}
	if p == nil {
		return bars, false
	}
	b, ok := previewCandle(last, *p, a.intervalMs(), now)
	if !ok {
		return bars, false
	}
	out := slices.Clone(bars)
	out[len(out)-1] = b
	return out, true
}

// Exchange event time and socket receipt time are different clocks.
// Keep the conservative REST cut, but order a dedicated preview against
// the forming frame by local receipt on the same candle subscription.
// The adapter filters regressing exchange times and clears preview on
// subsequent candle frames. Legacy observations retain the old guard.
func marketVendorPricePreview(last market.Bar, frame *marketVendorForming, p *market.CandlePricePreview, closedThrough, verifiedAt, period, now int64, eth bool) (market.Bar, bool) {
	if p == nil || last.T <= closedThrough || last.Session == "" || !validVendorClosed(last) {
		return last, false
	}
	if verifiedAt <= 0 {
		return last, false
	}
	receivedAt := p.ReceivedAt
	if receivedAt == 0 {
		receivedAt = p.At
	}
	if receivedAt <= verifiedAt || receivedAt > now+2_000 {
		return last, false
	}
	if p.At <= verifiedAt {
		// The vendor's whole-second event time cannot order two events
		// within the REST request's millisecond. Admit only a later,
		// reliable, trade-active preview within that same second and
		// bucket. This is display evidence, not an official trade cut.
		if p.At == verifiedAt || p.At%1000 != 0 || p.At/1000 != verifiedAt/1000 ||
			!p.HasTradeActivity || frame == nil || frame.Bar.T != last.T ||
			!p.Order.Valid() || !frame.Order.Valid() ||
			p.Order.Connection != frame.Order.Connection || p.Order.Sequence <= frame.Order.Sequence {
			return last, false
		}
	}
	if frame != nil && frame.Bar.T >= last.T {
		// Prefer proven connection-local order. A reconnect cannot compare
		// its sequence with a former socket. Legacy frames retain the
		// conservative strictly-later receipt requirement.
		if p.Order.Valid() && frame.Order.Valid() {
			if p.Order.Connection != frame.Order.Connection || p.Order.Sequence <= frame.Order.Sequence {
				return last, false
			}
		} else if receivedAt <= frame.At {
			return last, false
		}
	}
	if !eth && !strings.EqualFold(p.Session, "intraday") {
		return last, false
	}
	return previewCandle(last, *p, period, now)
}

// Missing dedicated previews must not prevent authoritative recovery.
// Reuse the existing bounded per-series throttle.
func (a *application) requestQuoteCandleRecovery(q market.Ticker, now int64) {
	if a.set.HubOff || !market.HubSupportsSymbol(q.Symbol) || q.ExchangeTime < now-120_000 || q.ExchangeTime > now+2_000 {
		return
	}
	for _, f := range a.feeds {
		epoch := f.marketSource.Load()
		if epoch == nil || epoch.source != market.ChartHub || len(f.cells) == 0 {
			continue
		}
		c := f.cells[0]
		if c.symbol != q.Symbol || c.marketSource != epoch || len(c.bars) == 0 {
			continue
		}
		if !market.IsUSStock(q.Symbol) && !epoch.vendorOHLCV {
			continue
		}
		if !(market.IsUSStock(q.Symbol) && a.set.StocksETH) && !strings.EqualFold(q.HubSession, "intraday") {
			continue
		}
		iv, ok := market.ParseInterval(c.interval)
		if !ok || !iv.Intraday() {
			continue
		}
		last := c.bars[len(c.bars)-1]
		if epoch.vendorOHLCV && q.HubSession != "" {
			epoch.vendorObserveQuote(q.ExchangeTime, now, iv.Ms())
		}
		if q.ExchangeTime >= last.T && (q.Last != last.C || q.ExchangeTime >= last.T+iv.Ms()) {
			if epoch.vendorOHLCV {
				epoch.vendorActivity.Store(now)
			}
			f.requestPreviewRecovery(c.interval, now)
		}
	}
}

// The preview provides a cheap trigger for authoritative pull recovery. It
// does not itself create a bar. Coalesce each series and cap request cadence
// even if the quote stream is very active; Hub enforces the shared quota.
func (f *sharedFeed) requestPreviewRecovery(interval string, now int64) {
	iv, ok := market.ParseInterval(interval)
	if !ok || !iv.Intraday() {
		return
	}
	delay := min(int64(22_000), max(int64(5_000), iv.Ms()/30))
	if epoch := f.marketSource.Load(); epoch != nil && epoch.vendorOHLCV {
		// Native short periods need a faster official tail refresh. One
		// coalesced request per feed, still subject to Hub quota/admission.
		delay = min(delay, max(int64(2_000), iv.Ms()/60))
	}
	for {
		last := f.lastPreviewPull.Load()
		if last != 0 && now-last < delay {
			return
		}
		if f.lastPreviewPull.CompareAndSwap(last, now) {
			select {
			case f.previewRecovery <- struct{}{}:
			default:
			}
			return
		}
	}
}

// The candle-axis marker and countdown use the same displayed candle.
// Independent Quote remains in the watch/detail panel and diagnostics.
func (a *application) marketChartPrice(last market.Bar, visual []market.Bar, preview bool) float64 {
	if a.share != nil {
		if e := a.share.marketSource.Load(); e != nil && e == a.cell.marketSource && e.vendorOHLCV && !a.replay.active && !a.replay.picking && a.set.Chart.Type != "renko" && a.set.Chart.Type != "heikin" {
			return visual[len(visual)-1].C
		}
	}
	if preview {
		return visual[len(visual)-1].C
	}
	return a.marketLinePrice(last)
}
