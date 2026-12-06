package main

import (
	"context"
	"sync"
	"time"

	"candle/market"
	"candle/wave"
)

// waveBarKey identifies a cached raw kline dataset per market, timeframe, session, and replay cutoff.
type waveBarKey struct {
	Symbol     string
	Interval   string
	Session    string
	Adjustment string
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
	DataRev         string
	AsOfMs          int64
	ReplayAt        int64
}

type waveBarEntry struct {
	bars       []wave.RawBar
	observedAt time.Time
	err        string
}

type waveInflightCall struct {
	done  chan struct{}
	entry waveBarEntry
	epoch uint64
}

// waveLRU is a simple bounded O(1)-evict cache used for wave bars and analysis results.
type waveLRU[K comparable, V any] struct {
	cap   int
	items map[K]V
	order []K
}

func newWaveLRU[K comparable, V any](capacity int) *waveLRU[K, V] {
	return &waveLRU[K, V]{cap: capacity, items: make(map[K]V, capacity)}
}

func (c *waveLRU[K, V]) get(k K) (V, bool) {
	v, ok := c.items[k]
	if !ok {
		return v, false
	}
	for i, existing := range c.order {
		if existing == k {
			c.order = append(c.order[:i], c.order[i+1:]...)
			c.order = append(c.order, k)
			break
		}
	}
	return v, true
}

func (c *waveLRU[K, V]) put(k K, v V) {
	if _, ok := c.items[k]; ok {
		c.items[k] = v
		_, _ = c.get(k)
		return
	}
	if len(c.order) >= c.cap && c.cap > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.items, oldest)
	}
	c.items[k] = v
	c.order = append(c.order, k)
}

func (c *waveLRU[K, V]) clear() {
	clear(c.items)
	c.order = c.order[:0]
}

func (c *waveLRU[K, V]) delete(k K) {
	if _, ok := c.items[k]; !ok {
		return
	}
	delete(c.items, k)
	for i, existing := range c.order {
		if existing == k {
			c.order = append(c.order[:i], c.order[i+1:]...)
			return
		}
	}
}

func (c *waveLRU[K, V]) len() int { return len(c.items) }

// waveDataManager coordinates deduplicated, bounded-concurrency multi-timeframe
// bar fetching and bounded analysis caching across chart cells.
type waveDataManager struct {
	mu          sync.Mutex
	barsLRU     *waveLRU[waveBarKey, waveBarEntry]
	analysisLRU *waveLRU[waveAnalysisKey, wave.AnalysisResult]
	inflight    map[waveBarKey]*waveInflightCall
	cooldown    map[waveBarKey]time.Time
	epochs      map[string]uint64
	sem         chan struct{}
}

func newWaveDataManager() *waveDataManager {
	return &waveDataManager{
		barsLRU:     newWaveLRU[waveBarKey, waveBarEntry](64),
		analysisLRU: newWaveLRU[waveAnalysisKey, wave.AnalysisResult](128),
		inflight:    make(map[waveBarKey]*waveInflightCall),
		cooldown:    make(map[waveBarKey]time.Time),
		epochs:      make(map[string]uint64),
		sem:         make(chan struct{}, 4),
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

func (m *waveDataManager) putCachedAnalysis(k waveAnalysisKey, res wave.AnalysisResult) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.analysisLRU.put(k, res)
}

func marketBarsToWaveRaw(bars []market.Bar, ivMs int64, source string) []wave.RawBar {
	return marketBarsToWaveRawFor(bars, ivMs, source, "", "")
}

func marketBarsToWaveRawFor(bars []market.Bar, ivMs int64, source, calendarName, intervalKey string) []wave.RawBar {
	out := make([]wave.RawBar, len(bars))
	for i, b := range bars {
		closeT := int64(0)
		if calendarName != "" && intervalKey != "" {
			if closeAt, ok := wave.ResolveBarCloseTime(calendarName, intervalKey, time.UnixMilli(b.T)); ok {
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

// existingBarsSnapshot checks active shared feeds on the main thread before fetching remotely,
// guaranteeing zero redundant REST calls or duplicate WebSocket streams.
func (a *application) existingBarsSnapshot(symbol, interval string) ([]market.Bar, bool) {
	if a.symbol == symbol && a.interval == interval && len(a.bars) > 0 && !a.replay.active {
		return append([]market.Bar(nil), a.bars...), true
	}
	if a.replay.active && a.symbol == symbol && a.interval == interval && len(a.bars) > 0 {
		return append([]market.Bar(nil), a.bars...), true
	}
	key := a.feedKey(symbol, interval)
	if f := a.feeds[key]; f != nil {
		for _, peer := range f.cells {
			if peer != nil && !peer.loading && len(peer.bars) > 0 && !peer.replay.active {
				return append([]market.Bar(nil), peer.bars...), true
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
	for {
		m.mu.Lock()
		epoch := m.epochs[key.Symbol]
		if key.ReplayAt == 0 {
			if ent, ok := m.barsLRU.get(key); ok {
				if cd, hasCD := m.cooldown[key]; hasCD && now.Sub(cd) < ttl {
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
		if call, ok := m.inflight[key]; ok {
			m.mu.Unlock()
			select {
			case <-call.done:
				if m.symbolEpoch(key.Symbol) != call.epoch {
					continue
				}
				return call.entry
			case <-ctx.Done():
				return waveBarEntry{err: ctx.Err().Error()}
			}
		}
		call := &waveInflightCall{done: make(chan struct{}), epoch: epoch}
		m.inflight[key] = call
		m.mu.Unlock()
		return m.fetchAndCacheBars(ctx, feed, key, endMs, limit, ivMs, ttl, now, call)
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
		delete(m.inflight, key)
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
		m.mu.Lock()
		m.cooldown[key] = now
		m.mu.Unlock()
		return call.entry
	}
	raw := marketBarsToWaveRawFor(bars, ivMs, "feed", wave.CalendarForSymbol(key.Symbol), key.Interval)
	ent := waveBarEntry{bars: raw, observedAt: now}
	call.entry = ent

	m.mu.Lock()
	if m.epochs[key.Symbol] == call.epoch {
		m.barsLRU.put(key, ent)
		m.cooldown[key] = now
	} else {
		call.entry = waveBarEntry{observedAt: now, err: "wave input invalidated during fetch"}
		ent = call.entry
	}
	m.mu.Unlock()
	return ent
}
