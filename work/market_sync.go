package main

import (
	"context"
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

// applyMarketQuotes is called on the UI thread. Keep the price, extended
// session state and alert input on the same accepted quote revision.
func (a *application) applyMarketQuotes(batch map[string]market.Ticker) {
	a.mergeMarketQuotes(batch, true)
}

func (a *application) mergeMarketQuotes(batch map[string]market.Ticker, notify bool) {
	now := time.Now()
	for _, t := range batch {
		previous:=a.quotes[t.Symbol]
		if !marketQuoteAccepts(previous, t) {
			continue
		}
		a.quotes[t.Symbol] = t
		if t.ExtKnown {
			if t.Ext != nil {
				a.ext[t.Symbol] = extState{q: *t.Ext, ok: true, asked: now}
			} else {
				a.ext[t.Symbol] = extState{asked: now}
			}
		}
		// A reference-only enrichment keeps the same exchange time and
		// last price. It must not replay a price alert.
		if notify && (t.ExchangeTime==0 || previous.ExchangeTime!=t.ExchangeTime || previous.Last!=t.Last) {
			a.onPrice(t.Symbol, t.Last)
		}
	}
}

// One pending UI task per subscription group. The latest accepted quote stays
// outside the UI queue until it is consumed, even while the window is hidden.
type marketQuoteMailbox struct {
	mu sync.Mutex
	pending map[string]market.Ticker
	scheduled bool
}

func (m *marketQuoteMailbox) offer(t market.Ticker) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending == nil {
		m.pending = make(map[string]market.Ticker)
	}
	if !marketQuoteAccepts(m.pending[t.Symbol], t) {
		return false
	}
	m.pending[t.Symbol] = t
	if m.scheduled {
		return false
	}
	m.scheduled = true
	return true
}

func (m *marketQuoteMailbox) drain() map[string]market.Ticker {
	m.mu.Lock()
	defer m.mu.Unlock()
	batch := m.pending
	m.pending, m.scheduled = nil, false
	return batch
}

type marketSyncState struct {
	watchEpoch uint64
	lastRecovery time.Time
	recovering bool
	cancel context.CancelFunc
}

func(s *marketSyncState)advanceWatch(){
	s.watchEpoch++
	if s.cancel!=nil{s.cancel()}
	s.cancel=nil
	s.recovering=false
	s.lastRecovery=time.Time{}
}

// A recovery snapshot must not replace a concurrently applied quote at
// the same exchange timestamp, or an untimed fallback received after cut.
func marketRecoveryQuoteAccepts(cut,current,incoming market.Ticker)bool{
	if incoming.ExchangeTime<=0||!marketQuoteAccepts(current,incoming){return false}
	if current==cut{return true}
	return current.ExchangeTime>0&&incoming.ExchangeTime>current.ExchangeTime
}

// Called on the UI thread on focus/show/restore. Recovery snapshots update
// display state but are not replayed as real-time alert events.
func (a *application) resumeMarketQuotes() {
	state := &a.marketSync
	if a.set.HubOff || state.recovering || time.Since(state.lastRecovery) < 3*time.Second {
		return
	}
	for _, f := range a.feeds {
		select {
		case f.recoverMarket <- struct{}{}:
		default:
		}
	}
	type request struct {
		feed market.Longbridge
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
		if feed, ok := a.feedOf(group[0]).(market.Longbridge); ok {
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
	epoch:=state.watchEpoch
	cut:=make(map[string]market.Ticker,len(list))
	for _,symbol:=range list{cut[symbol]=a.quotes[symbol]}
	a.spawn(func(){
		defer cancel()
		var workers sync.WaitGroup
		jobs:=make(chan request,len(requests))
		for _,req:=range requests{jobs<-req}
		close(jobs)
		for range min(3,len(requests)){
			workers.Go(func(){
				for req:=range jobs{
					if ctx.Err()!=nil{return}
					rows,_:=req.feed.FreshQuotes(ctx,req.symbols)
					if len(rows)==0{continue}
					// Commit partial successes as soon as each batch completes.
					// Another focus event or watch replacement cannot be
					// cleared by a stale completion callback.
					a.post(func(){
						if epoch!=state.watchEpoch||a.set.HubOff{return}
						got:=make(map[string]market.Ticker,len(rows))
						for _,row:=range rows{
							if marketRecoveryQuoteAccepts(cut[row.Symbol],a.quotes[row.Symbol],row){got[row.Symbol]=row}
						}
						a.mergeMarketQuotes(got,false)
					})
				}
			})
		}
		workers.Wait()
		a.post(func(){
			if epoch!=state.watchEpoch{return}
			state.recovering=false
			state.cancel=nil
		})
	})
}

// marketLinePrice selects the live price independently of OHLCV. Historical
// replay, synthetic bricks and regular-only charts keep their own price basis.
func (a *application) marketLinePrice(last market.Bar) float64 {
	if a.set.HubOff || !market.HubSupportsSymbol(a.symbol) || a.replay.active || a.replay.picking || a.set.Chart.Type == "renko" {
		return last.C
	}
	q := a.quotes[a.symbol]
	if q.ExchangeTime <= 0 || q.ExchangeTime < last.T || q.Last <= 0 {
		return last.C
	}
	if market.IsUSStock(a.symbol) && !a.eth() && q.Ext != nil {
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
		f.requestPreviewRecovery(interval,time.Now().UnixMilli())
	}
	if f.previewPaintPending.CompareAndSwap(false,true) {
		a.post(func() { f.previewPaintPending.Store(false) })
	}
}

// previewCandle returns a display copy of an existing forming bar. A quote
// is not a trade tape: neither volume nor Open is inferred. A missing bucket
// remains missing until the candle stream/authoritative pull supplies it.
func previewCandle(last market.Bar, p market.CandlePricePreview, ivMs, now int64) (market.Bar, bool) {
	if p.T != last.T || p.At < last.T || p.At >= last.T+ivMs ||
		now >= last.T+ivMs || p.At < now-120_000 || p.At > now+2_000 ||
		p.Price <= 0 || p.Price == last.C ||
		(last.Session != "" && !strings.EqualFold(last.Session,p.Session)) {
		return last,false
	}
	last.C = p.Price
	last.H, last.L = max(last.H,p.Price), min(last.L,p.Price)
	return last,true
}

func (a *application) marketPreviewBars(bars []market.Bar, now int64) ([]market.Bar,bool) {
	if len(bars)==0 || a.share==nil || a.set.HubOff || a.replay.active || a.replay.picking ||
		!market.IsUSStock(a.symbol) || a.intervalMs() >= 86_400_000 ||
		a.set.Chart.Type=="renko" || a.set.Chart.Type=="heikin" {
		return bars,false
	}
	p := a.share.pricePreview.Load()
	if p==nil || (!a.eth() && !strings.EqualFold(p.Session,"intraday")) ||
		p.At < a.quotes[a.symbol].ExchangeTime {
		return bars,false
	}
	b,ok := previewCandle(bars[len(bars)-1],*p,a.intervalMs(),now)
	if !ok { return bars,false }
	out := slices.Clone(bars)
	out[len(out)-1]=b
	return out,true
}

// The preview provides a cheap trigger for authoritative pull recovery. It
// does not itself create a bar. Coalesce each series and cap request cadence
// even if the quote stream is very active; Hub enforces the shared quota.
func (f *sharedFeed) requestPreviewRecovery(interval string, now int64) {
	iv, ok := market.ParseInterval(interval)
	if !ok || !iv.Intraday() {
		return
	}
	delay := min(int64(22_000),max(int64(5_000),iv.Ms()/30))
	for {
		last := f.lastPreviewPull.Load()
		if last != 0 && now-last < delay {
			return
		}
		if f.lastPreviewPull.CompareAndSwap(last,now) {
			select { case f.previewRecovery <- struct{}{}: default: }
			return
		}
	}
}
