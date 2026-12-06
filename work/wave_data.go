package main

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"candle/market"
	"candle/wave"
)

// waveBarKey identifies a cached raw kline dataset per market, timeframe, session, data source, and replay cutoff.
type waveBarKey struct {
	Symbol     string
	Interval   string
	Session    string
	Adjustment string
	DataSource string
	ReplayAt   int64 // 0 for live, bar close cutoff ms for replay
}

type waveAnalysisKey struct {
	Symbol          string
	Market          string
	Interval        string
	Session         string
	Adjustment      string
	Calendar        string
	CalendarVersion string
	DataSource      string
	AlgoVer         string
	ConfigHash      string
	ScaleMode       wave.ScaleMode
	EffectiveScale  wave.ScaleMode
	DataRev         string
	AsOfMs          int64
	ReplayAt        int64
}

type waveFullSeriesKey struct {
	Symbol          string
	Interval        string
	Session         string
	Adjustment      string
	Calendar        string
	CalendarVersion string
	DataSource      string
	AlgoVer         string
	ConfigHash      string
	ScaleMode       wave.ScaleMode
	DataRev         string
	Extended        bool
	LastClosed      bool
	ReplayAt        int64
}

type waveFullSeriesEntry struct {
	states     []wave.BarWaveState
	times      []int64
	observedAt time.Time
	err        string
}

type waveBarEntry struct {
	bars       []wave.RawBar
	observedAt time.Time
	err        string
}

type waveInflightCall struct {
	done         chan struct{}
	waiterSignal chan struct{}
	entry        waveBarEntry
	epoch        uint64
	waiters      int
	finished     bool
	cancel       context.CancelFunc
}

type waveFailure struct {
	err       string
	failedAt  time.Time
	expiresAt time.Time
}

const waveFailureBackoff = 2 * time.Second

type waveLRUEntry[K comparable, V any] struct {
	key K
	val V
}

// waveLRU is a bounded O(1) map plus doubly-linked recency list.
type waveLRU[K comparable, V any] struct {
	cap   int
	items map[K]*list.Element
	order *list.List
}

func newWaveLRU[K comparable, V any](capacity int) *waveLRU[K, V] {
	return &waveLRU[K, V]{cap: capacity, items: make(map[K]*list.Element, capacity), order: list.New()}
}

func (c *waveLRU[K, V]) get(k K) (V, bool) {
	e, ok := c.items[k]
	if !ok {
		var zero V
		return zero, false
	}
	c.order.MoveToFront(e)
	return e.Value.(waveLRUEntry[K, V]).val, true
}

func (c *waveLRU[K, V]) put(k K, v V) {
	if e, ok := c.items[k]; ok {
		e.Value = waveLRUEntry[K, V]{key: k, val: v}
		c.order.MoveToFront(e)
		return
	}
	if c.cap <= 0 {
		return
	}
	if len(c.items) >= c.cap {
		oldest := c.order.Back()
		if oldest != nil {
			entry := oldest.Value.(waveLRUEntry[K, V])
			delete(c.items, entry.key)
			c.order.Remove(oldest)
		}
	}
	e := c.order.PushFront(waveLRUEntry[K, V]{key: k, val: v})
	c.items[k] = e
}

func (c *waveLRU[K, V]) clear() {
	clear(c.items)
	c.order.Init()
}

func (c *waveLRU[K, V]) delete(k K) {
	e, ok := c.items[k]
	if !ok {
		return
	}
	delete(c.items, k)
	c.order.Remove(e)
}

func (c *waveLRU[K, V]) len() int { return len(c.items) }

// waveDataManager coordinates deduplicated, bounded-concurrency multi-timeframe
// bar fetching and bounded analysis caching across chart cells.
type waveDataManager struct {
	mu             sync.Mutex
	barsLRU        *waveLRU[waveBarKey, waveBarEntry]
	analysisLRU    *waveLRU[waveAnalysisKey, wave.AnalysisResult]
	fullSeriesLRU  *waveLRU[waveFullSeriesKey, waveFullSeriesEntry]
	inflight       map[waveBarKey]*waveInflightCall
	successAt      *waveLRU[waveBarKey, time.Time]
	failures       *waveLRU[waveBarKey, waveFailure]
	epochs         map[string]uint64
	sem            chan struct{}
	analysisHits   uint64
	analysisMisses uint64
}

func newWaveDataManager() *waveDataManager {
	return &waveDataManager{
		barsLRU:       newWaveLRU[waveBarKey, waveBarEntry](64),
		analysisLRU:   newWaveLRU[waveAnalysisKey, wave.AnalysisResult](128),
		fullSeriesLRU: newWaveLRU[waveFullSeriesKey, waveFullSeriesEntry](32),
		inflight:      make(map[waveBarKey]*waveInflightCall),
		successAt:     newWaveLRU[waveBarKey, time.Time](128),
		failures:      newWaveLRU[waveBarKey, waveFailure](128),
		epochs:        make(map[string]uint64),
		sem:           make(chan struct{}, 4),
	}
}

func (m *waveDataManager) invalidateSymbol(symbol string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.epochs[symbol]++
	for k := range m.barsLRU.items {
		if k.Symbol == symbol {
			m.barsLRU.delete(k)
		}
	}
	for k := range m.analysisLRU.items {
		if k.Symbol == symbol {
			m.analysisLRU.delete(k)
		}
	}
	for k := range m.fullSeriesLRU.items {
		if k.Symbol == symbol {
			m.fullSeriesLRU.delete(k)
		}
	}
	for k := range m.successAt.items {
		if k.Symbol == symbol {
			m.successAt.delete(k)
		}
	}
	for k := range m.failures.items {
		if k.Symbol == symbol {
			m.failures.delete(k)
		}
	}
}

func (m *waveDataManager) invalidateInterval(symbol, interval string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.epochs[symbol]++
	for k := range m.barsLRU.items {
		if k.Symbol == symbol && k.Interval == interval {
			m.barsLRU.delete(k)
		}
	}
	for k := range m.analysisLRU.items {
		if k.Symbol == symbol {
			m.analysisLRU.delete(k)
		}
	}
	for k := range m.fullSeriesLRU.items {
		if k.Symbol == symbol {
			m.fullSeriesLRU.delete(k)
		}
	}
	for k := range m.successAt.items {
		if k.Symbol == symbol && k.Interval == interval {
			m.successAt.delete(k)
		}
	}
	for k := range m.failures.items {
		if k.Symbol == symbol && k.Interval == interval {
			m.failures.delete(k)
		}
	}
}

func (m *waveDataManager) invalidateAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for sym := range m.epochs {
		m.epochs[sym]++
	}
	for k := range m.barsLRU.items {
		m.epochs[k.Symbol]++
	}
	for k := range m.analysisLRU.items {
		m.epochs[k.Symbol]++
	}
	for k := range m.fullSeriesLRU.items {
		m.epochs[k.Symbol]++
	}
	for k := range m.inflight {
		m.epochs[k.Symbol]++
	}
	m.barsLRU.clear()
	m.analysisLRU.clear()
	m.fullSeriesLRU.clear()
	m.successAt.clear()
	m.failures.clear()
}

func (m *waveDataManager) symbolEpoch(symbol string) uint64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.epochs[symbol]
}

func (m *waveDataManager) getCachedAnalysis(k waveAnalysisKey) (wave.AnalysisResult, bool) {
	if m == nil {
		return wave.AnalysisResult{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.analysisLRU.get(k)
}

func (m *waveDataManager) getCachedAnalysisForScale(k waveAnalysisKey, requested wave.ScaleMode) (wave.AnalysisResult, bool) {
	if m == nil {
		return wave.AnalysisResult{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if requested == wave.ScaleAuto {
		for _, eff := range []wave.ScaleMode{wave.ScaleLog, wave.ScaleLinear} {
			k.EffectiveScale = eff
			if res, ok := m.analysisLRU.get(k); ok {
				m.analysisHits++
				return res, true
			}
		}
		m.analysisMisses++
		return wave.AnalysisResult{}, false
	}
	k.EffectiveScale = wave.NormalizeScaleMode(string(requested))
	if res, ok := m.analysisLRU.get(k); ok {
		m.analysisHits++
		return res, true
	}
	m.analysisMisses++
	return wave.AnalysisResult{}, false
}

func (m *waveDataManager) putCachedAnalysis(k waveAnalysisKey, res wave.AnalysisResult) {
	if m == nil {
		return
	}
	if res.ScaleUsed != "" {
		k.EffectiveScale = res.ScaleUsed
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.analysisLRU.put(k, res)
}

func (m *waveDataManager) getCachedFullSeries(k waveFullSeriesKey) (waveFullSeriesEntry, bool) {
	if m == nil {
		return waveFullSeriesEntry{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fullSeriesLRU.get(k)
}

func (m *waveDataManager) putCachedFullSeries(k waveFullSeriesKey, ent waveFullSeriesEntry) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fullSeriesLRU.put(k, ent)
}

func liveAnalysisBoundaryMs(calName string, dailyRaw, hourlyRaw []wave.RawBar, asOf time.Time) int64 {
	asOfUTC := asOf.UTC()
	asOfMs := asOfUTC.UnixMilli()
	var boundary int64
	if n := len(dailyRaw); n > 0 {
		last := dailyRaw[n-1]
		if last.CloseTime > 0 && last.CloseTime <= asOfMs {
			boundary = max(boundary, last.CloseTime)
		} else {
			boundary = max(boundary, last.Time)
		}
	}
	if n := len(hourlyRaw); n > 0 {
		last := hourlyRaw[n-1]
		if last.CloseTime > 0 && last.CloseTime <= asOfMs {
			boundary = max(boundary, last.CloseTime)
		} else {
			boundary = max(boundary, last.Time)
		}
	}
	cal := wave.LookupCalendar(calName)
	local := asOfUTC.In(cal.Loc)
	for offset := -1; offset <= 1; offset++ {
		d := time.Date(local.Year(), local.Month(), local.Day()+offset, 0, 0, 0, 0, time.UTC)
		if w, ok := cal.SessionWindowFor(d); ok {
			if !w.Open.After(asOfUTC) {
				boundary = max(boundary, w.Open.UnixMilli())
			}
			if !w.Close.After(asOfUTC) {
				boundary = max(boundary, w.Close.UnixMilli())
			}
		}
	}
	return boundary
}

func marketBarsToWaveRaw(bars []market.Bar, ivMs int64, source string) []wave.RawBar {
	return marketBarsToWaveRawFor(bars, ivMs, source, "", "")
}

func marketBarsToWaveRawFor(bars []market.Bar, ivMs int64, source, calendarName, intervalKey string) []wave.RawBar {
	return marketBarsToWaveRawForSession(bars, ivMs, source, calendarName, "", intervalKey)
}

func marketBarsToWaveRawForSession(bars []market.Bar, ivMs int64, source, calendarName, session, intervalKey string) []wave.RawBar {
	out := make([]wave.RawBar, len(bars))
	for i, b := range bars {
		closeT := int64(0)
		if calendarName != "" && intervalKey != "" {
			effSession := session
			if b.Session != "" {
				effSession = b.Session
			}
			if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calendarName, effSession, intervalKey, time.UnixMilli(b.T)); ok {
				closeT = closeAt.UnixMilli()
			}
		} else if ivMs > 0 {
			closeT = b.T + ivMs
		}
		out[i] = wave.RawBar{
			Time:      b.T,
			CloseTime: closeT,
			Open:      b.O,
			High:      b.H,
			Low:       b.L,
			Close:     b.C,
			Volume:    b.V,
			Session:   b.Session,
			Source:    source,
		}
	}
	return out
}

func waveMarketSessionTag(a *application, symbol string) string {
	if market.IsUSStock(symbol) {
		if a.set.StocksETH {
			return "eth"
		}
		return "rth"
	}
	if len(symbol) > 4 && symbol[:4] == "CME:" {
		if a.set.FuturesRTH {
			return "rth"
		}
		return "eth"
	}
	return "default"
}

func waveAdjustmentTag(a *application, symbol string) string {
	switch {
	case market.IsUSStock(symbol) && a.set.HubOff:
		return "split"
	case market.IsUSStock(symbol), market.IsEastmoney(symbol):
		return "forward"
	default:
		return "none"
	}
}

func (a *application) waveFeedFor(symbol string) market.Feed {
	if a == nil {
		return nil
	}
	if a.waveFeed != nil {
		return a.waveFeed(symbol)
	}
	return a.barFeed(symbol)
}

func waveSourceTag(a *application, symbol string) string {
	if a == nil {
		return ""
	}
	feed := a.waveFeedFor(symbol)
	tag := fmt.Sprintf("%T", feed)
	if market.IsUSStock(symbol) || market.IsEastmoney(symbol) {
		cfg := a.currentHubConfig()
		tag += fmt.Sprintf("|hub=%t|embOff=%t|reg=%s|url=%s", !cfg.off, cfg.embeddedOff, cfg.region, cfg.url)
	}
	return tag
}

// existingBarsSnapshot checks active shared feeds on the main thread before fetching remotely,
// guaranteeing zero redundant REST calls or duplicate WebSocket streams.
func (a *application) existingBarsSnapshot(symbol, interval string, replayAt int64) ([]market.Bar, bool) {
	if a.symbol == symbol && a.interval == interval && len(a.bars) > 0 && !a.replay.active {
		if replayAt <= 0 || a.bars[0].T <= replayAt {
			return append([]market.Bar(nil), a.bars...), true
		}
	}
	if a.replay.active && a.symbol == symbol && a.interval == interval && len(a.bars) > 0 {
		return append([]market.Bar(nil), a.bars...), true
	}
	key := a.feedKey(symbol, interval)
	if f := a.feeds[key]; f != nil {
		for _, peer := range f.cells {
			if peer != nil && !peer.loading && len(peer.bars) > 0 && !peer.replay.active {
				if replayAt <= 0 || peer.bars[0].T <= replayAt {
					return append([]market.Bar(nil), peer.bars...), true
				}
			}
		}
	}
	return nil, false
}

// fetchBarsWithDedupe fetches up to maxBars bars for (symbol, interval) using singleflight deduplication
// and bounded worker concurrency, without ever opening extra streaming connections.
func (m *waveDataManager) fetchBarsWithDedupe(
	ctx context.Context,
	feed market.Feed,
	key waveBarKey,
	endMs int64,
	limit int,
	ivMs int64,
	ttl time.Duration,
	now time.Time,
) waveBarEntry {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		m.mu.Lock()
		epoch := m.epochs[key.Symbol]
		if key.ReplayAt == 0 {
			if ent, ok := m.barsLRU.get(key); ok {
				if cachedAt, hasTime := m.successAt.get(key); hasTime && now.Sub(cachedAt) < ttl {
					m.mu.Unlock()
					return ent
				}
			}
		} else {
			if ent, ok := m.barsLRU.get(key); ok {
				m.mu.Unlock()
				return ent
			}
		}
		if failed, ok := m.failures.get(key); ok {
			if now.Before(failed.expiresAt) {
				m.mu.Unlock()
				return waveBarEntry{observedAt: failed.failedAt, err: failed.err}
			}
			m.failures.delete(key)
		}
		if call, ok := m.inflight[key]; ok {
			call.waiters++
			select {
			case call.waiterSignal <- struct{}{}:
			default:
			}
			m.mu.Unlock()
			entry, canceled := m.awaitWaveCall(ctx, key, call)
			if canceled {
				return entry
			}
			if m.symbolEpoch(key.Symbol) != call.epoch {
				return waveBarEntry{err: "wave input invalidated during fetch"}
			}
			return entry
		}
		sharedCtx, cancel := sharedWaveContext(ctx)
		call := &waveInflightCall{done: make(chan struct{}), waiterSignal: make(chan struct{}, 1), epoch: epoch, waiters: 1, cancel: cancel}
		m.inflight[key] = call
		m.mu.Unlock()
		go m.fetchAndCacheBars(sharedCtx, feed, key, endMs, limit, ivMs, ttl, now, call)
		entry, canceled := m.awaitWaveCall(ctx, key, call)
		if canceled {
			return entry
		}
		if m.symbolEpoch(key.Symbol) != call.epoch {
			return waveBarEntry{err: "wave input invalidated during fetch"}
		}
		return entry
	}
}

func sharedWaveContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	parent := context.WithoutCancel(ctx)
	return context.WithTimeout(parent, 30*time.Second)
}

func (m *waveDataManager) awaitWaveCall(ctx context.Context, key waveBarKey, call *waveInflightCall) (waveBarEntry, bool) {
	select {
	case <-call.done:
		return call.entry, false
	case <-ctx.Done():
		m.mu.Lock()
		if !call.finished && m.inflight[key] == call {
			call.waiters--
			if call.waiters == 0 {
				delete(m.inflight, key)
				call.cancel()
			}
		}
		m.mu.Unlock()
		return waveBarEntry{err: ctx.Err().Error()}, true
	}
}

func (m *waveDataManager) fetchAndCacheBars(
	ctx context.Context,
	feed market.Feed,
	key waveBarKey,
	endMs int64,
	limit int,
	ivMs int64,
	ttl time.Duration,
	now time.Time,
	call *waveInflightCall,
) waveBarEntry {
	defer func() {
		m.mu.Lock()
		if m.inflight[key] == call {
			delete(m.inflight, key)
		}
		call.finished = true
		call.cancel()
		close(call.done)
		m.mu.Unlock()
	}()

	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		call.entry = waveBarEntry{err: ctx.Err().Error()}
		return call.entry
	}

	bars, err := feed.Klines(ctx, key.Symbol, key.Interval, endMs, limit)
	if err != nil {
		call.entry = waveBarEntry{observedAt: now, err: err.Error()}
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			m.mu.Lock()
			m.failures.put(key, waveFailure{err: err.Error(), failedAt: now, expiresAt: now.Add(waveFailureBackoff)})
			m.mu.Unlock()
		}
		return call.entry
	}
	raw := marketBarsToWaveRawForSession(bars, ivMs, "feed", wave.CalendarForSymbol(key.Symbol), key.Session, key.Interval)
	ent := waveBarEntry{bars: raw, observedAt: now}
	call.entry = ent

	m.mu.Lock()
	if m.epochs[key.Symbol] == call.epoch {
		m.barsLRU.put(key, ent)
		m.successAt.put(key, now)
		m.failures.delete(key)
	} else {
		call.entry = waveBarEntry{observedAt: now, err: "wave input invalidated during fetch"}
		ent = call.entry
	}
	m.mu.Unlock()
	return ent
}
