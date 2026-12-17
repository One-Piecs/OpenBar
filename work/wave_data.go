package main

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"candle/market"
	"candle/wave"
)

// waveBarKey identifies a cached raw kline dataset per market, timeframe, session, data source, and replay cutoff.
type waveBarKey struct {
	RecentOnly bool // panel-only recovery; never consumed by full/Pine callers
	RecentCount int // isolated request size for bounded recovery
	PanelFailure bool // panel gate only; never used to fetch bars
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
	fetchedAt  time.Time
	err        string
}

type waveInflightCall struct {
	done     chan struct{}
	entry    waveBarEntry
	epoch    uint64
	waiters  int
	finished bool
	cancel   context.CancelFunc
}

type waveFailure struct {
	err       string
	failedAt  time.Time
	expiresAt time.Time
}

const (
	waveFailureBackoff   = 2 * time.Second
	waveVendorFailureBackoff = 15 * time.Minute
	wavePanelTransientBackoff = time.Minute
	waveBarsMaxBytes     = 16 << 20
	waveAnalysisMaxBytes = 32 << 20
	waveFullMaxBytes     = 32 << 20
	waveMaxTrackedEpochs = 512
)

type waveLRUEntry[K comparable, V any] struct {
	key    K
	val    V
	weight int64
}

// waveLRU is a bounded O(1) map plus doubly-linked recency list with optional byte-weight eviction.
type waveLRU[K comparable, V any] struct {
	cap      int
	maxBytes int64
	curBytes int64
	weigh    func(V) int64
	items    map[K]*list.Element
	order    *list.List
}

func newWaveLRU[K comparable, V any](capacity int) *waveLRU[K, V] {
	return &waveLRU[K, V]{cap: capacity, items: make(map[K]*list.Element, capacity), order: list.New()}
}

func newWeightedWaveLRU[K comparable, V any](capacity int, maxBytes int64, weigh func(V) int64) *waveLRU[K, V] {
	return &waveLRU[K, V]{cap: capacity, maxBytes: maxBytes, weigh: weigh, items: make(map[K]*list.Element, capacity), order: list.New()}
}

func (c *waveLRU[K, V]) entryWeight(v V) int64 {
	if c.weigh == nil {
		return 0
	}
	return max(int64(1), c.weigh(v))
}

func (c *waveLRU[K, V]) evictBack() bool {
	oldest := c.order.Back()
	if oldest == nil {
		return false
	}
	entry := oldest.Value.(waveLRUEntry[K, V])
	delete(c.items, entry.key)
	c.order.Remove(oldest)
	c.curBytes -= entry.weight
	return true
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
	w := c.entryWeight(v)
	if e, ok := c.items[k]; ok {
		old := e.Value.(waveLRUEntry[K, V])
		c.curBytes += w - old.weight
		e.Value = waveLRUEntry[K, V]{key: k, val: v, weight: w}
		c.order.MoveToFront(e)
		for c.maxBytes > 0 && c.curBytes > c.maxBytes && c.order.Len() > 1 {
			if !c.evictBack() {
				break
			}
		}
		return
	}
	if c.cap <= 0 && c.maxBytes <= 0 {
		return
	}
	for c.order.Len() > 0 && ((c.cap > 0 && len(c.items) >= c.cap) || (c.maxBytes > 0 && c.curBytes+w > c.maxBytes)) {
		if !c.evictBack() {
			break
		}
	}
	e := c.order.PushFront(waveLRUEntry[K, V]{key: k, val: v, weight: w})
	c.items[k] = e
	c.curBytes += w
}

func (c *waveLRU[K, V]) clear() {
	clear(c.items)
	c.order.Init()
	c.curBytes = 0
}

func (c *waveLRU[K, V]) delete(k K) {
	e, ok := c.items[k]
	if !ok {
		return
	}
	entry := e.Value.(waveLRUEntry[K, V])
	delete(c.items, k)
	c.order.Remove(e)
	c.curBytes -= entry.weight
}

func (c *waveLRU[K, V]) len() int     { return len(c.items) }
func (c *waveLRU[K, V]) bytes() int64 { return c.curBytes }

func weighWaveBarEntry(v waveBarEntry) int64 {
	return int64(len(v.bars))*128 + 256
}

func weighWaveAnalysisResult(res wave.AnalysisResult) int64 {
	total := int64(1024)
	for _, row := range res.Levels {
		if row == nil {
			continue
		}
		total += int64(len(row.Bars))*160 + int64(len(row.Pivots))*96 +
			int64(len(row.WaveMarks))*128 + int64(len(row.Segments))*160 +
			int64(len(row.SubWaves))*256 + 1024
	}
	return total
}

func weighWaveFullEntry(v waveFullSeriesEntry) int64 {
	return int64(len(v.states))*256 + int64(len(v.times))*8 + 512
}

// waveDataManager coordinates deduplicated, bounded-concurrency multi-timeframe
// bar fetching and byte-weighted analysis caching across chart cells.
type waveDataManager struct {
	mu             sync.Mutex
	ctx            context.Context
	cancel         context.CancelFunc
	closed         bool
	barsLRU        *waveLRU[waveBarKey, waveBarEntry]
	analysisLRU    *waveLRU[waveAnalysisKey, wave.AnalysisResult]
	fullSeriesLRU  *waveLRU[waveFullSeriesKey, waveFullSeriesEntry]
	inflight       map[waveBarKey]*waveInflightCall
	failures       *waveLRU[waveBarKey, waveFailure]
	epochs         *waveLRU[string, uint64]
	epochSeq       uint64
	sem            chan struct{}
	analysisHits   uint64
	analysisMisses uint64
}

func newWaveDataManager() *waveDataManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &waveDataManager{
		ctx:           ctx,
		cancel:        cancel,
		barsLRU:       newWeightedWaveLRU[waveBarKey, waveBarEntry](64, waveBarsMaxBytes, weighWaveBarEntry),
		analysisLRU:   newWeightedWaveLRU[waveAnalysisKey, wave.AnalysisResult](128, waveAnalysisMaxBytes, weighWaveAnalysisResult),
		fullSeriesLRU: newWeightedWaveLRU[waveFullSeriesKey, waveFullSeriesEntry](32, waveFullMaxBytes, weighWaveFullEntry),
		inflight:      make(map[waveBarKey]*waveInflightCall),
		failures:      newWaveLRU[waveBarKey, waveFailure](128),
		epochs:        newWaveLRU[string, uint64](waveMaxTrackedEpochs),
		sem:           make(chan struct{}, 4),
	}
}

func (m *waveDataManager) ensureLifecycleLocked() {
	if m.ctx == nil {
		m.ctx, m.cancel = context.WithCancel(context.Background())
	}
}

func (m *waveDataManager) bumpSymbolEpochLocked(symbol string) uint64 {
	m.epochSeq++
	if m.epochs != nil {
		m.epochs.put(symbol, m.epochSeq)
	}
	return m.epochSeq
}

func (m *waveDataManager) currentEpochLocked(symbol string) uint64 {
	if m.epochs == nil {
		return m.epochSeq
	}
	if v, ok := m.epochs.get(symbol); ok {
		return v
	}
	return 0
}

func (m *waveDataManager) close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	cancel := m.cancel
	for k, call := range m.inflight {
		delete(m.inflight, k)
		if call != nil && call.cancel != nil {
			call.cancel()
		}
	}
	m.barsLRU.clear()
	m.analysisLRU.clear()
	m.fullSeriesLRU.clear()
	m.failures.clear()
	if m.epochs != nil {
		m.epochs.clear()
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *waveDataManager) invalidateSymbol(symbol string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bumpSymbolEpochLocked(symbol)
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
	for k,e := range m.failures.items {
		if k.Symbol == symbol {
			f:=e.Value.(waveLRUEntry[waveBarKey,waveFailure]).val
			if k.PanelFailure||waveHistoryFailureDelay(k,f.err)==waveVendorFailureBackoff{continue}
			m.failures.delete(k)
		}
	}
	for k := range m.inflight {
		if k.Symbol == symbol {
			delete(m.inflight, k)
		}
	}
}

func (m *waveDataManager) invalidateInterval(symbol, interval string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bumpSymbolEpochLocked(symbol)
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
	for k,e := range m.failures.items {
		if k.Symbol == symbol && k.Interval == interval {
			f:=e.Value.(waveLRUEntry[waveBarKey,waveFailure]).val
			if k.PanelFailure||waveHistoryFailureDelay(k,f.err)==waveVendorFailureBackoff{continue}
			m.failures.delete(k)
		}
	}
	for k := range m.inflight {
		if k.Symbol == symbol && k.Interval == interval {
			delete(m.inflight, k)
		}
	}
}

func (m *waveDataManager) invalidateAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	syms := make(map[string]struct{}, len(m.inflight)+8)
	if m.epochs != nil {
		for sym := range m.epochs.items {
			syms[sym] = struct{}{}
		}
	}
	for k := range m.barsLRU.items {
		syms[k.Symbol] = struct{}{}
	}
	for k := range m.analysisLRU.items {
		syms[k.Symbol] = struct{}{}
	}
	for k := range m.fullSeriesLRU.items {
		syms[k.Symbol] = struct{}{}
	}
	for k := range m.inflight {
		syms[k.Symbol] = struct{}{}
		delete(m.inflight, k)
	}
	for sym := range syms {
		m.bumpSymbolEpochLocked(sym)
	}
	m.barsLRU.clear()
	m.analysisLRU.clear()
	m.fullSeriesLRU.clear()
	m.failures.clear()
}

func (m *waveDataManager) symbolEpoch(symbol string) uint64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentEpochLocked(symbol)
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

// Check the generation and commit under the same lock: a source switch
// cannot invalidate the cache between validation and publication.
func (m *waveDataManager) putFullSeriesAtEpoch(k waveFullSeriesKey,ent waveFullSeriesEntry,epoch uint64)bool{
	if m==nil{return false}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed||m.currentEpochLocked(k.Symbol)!=epoch{return false}
	m.fullSeriesLRU.put(k,ent)
	return true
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
	return analysisSessionTag(a, symbol)
}


func waveAdjustmentTag(a *application, symbol string) string {
	return waveAdjustmentFor(a,symbol,a.interval)
}

func waveAdjustmentFor(a *application, symbol, interval string) string {
	return marketAnalysisAdjustment(a, symbol, interval)
}

func (a *application) waveFeedFor(symbol string) market.Feed {
	if a == nil {
		return nil
	}
	if a.waveFeed != nil {
		return a.waveFeed(symbol)
	}
	feed:=a.barFeed(symbol)
	if lb,ok:=feed.(market.ChartFeed);ok{
		// The main chart's applied source is authoritative. A fallback's
		// corporate-action basis is not attested; do not build full MTF on it.
		if a.waveHubSourceBlocked(symbol){return nil}
		var endpoint *market.ChartEndpointScope
		if e:=a.waveAppliedEpoch(symbol,a.interval);e!=nil{endpoint=e.endpoint}
		return market.PinnedHistory{ChartFeed: lb.WithChartAdjustment(waveAdjustmentFor(a,symbol,a.interval)), Source: market.ChartHub, Endpoint: endpoint}
	}
	return feed
}

func waveHubHistoryDiagnostic(err error) string { return market.HistoryDiagnostic(err) }

func waveSourceTag(a *application, symbol string) string {
	if a == nil {
		return ""
	}
	feed := a.waveFeedFor(symbol)
	tag := fmt.Sprintf("%T", feed)
	if _, pinned := feed.(market.PinnedHistory); pinned {
		tag = "main.wavePinnedHub" // preserve the existing cache namespace
	}
	if market.IsUSStock(symbol) || market.IsEastmoney(symbol) {
		cfg := a.currentHubConfig()
		tag += fmt.Sprintf("|hub=%t|embOff=%t|reg=%s|url=%s", !cfg.off, cfg.embeddedOff, cfg.region, cfg.url)
		if e:=a.waveAppliedEpoch(symbol,a.interval);e!=nil{
			tag+=fmt.Sprintf("|source=%d",e.source)
			if e.endpoint!=nil{tag+=fmt.Sprintf("|epoch=%p",e.endpoint)}
		}
		tag+="|basis="+waveAdjustmentFor(a,symbol,a.interval)
	}
	return tag
}

// existingBarsSnapshot checks active shared feeds on the main thread before fetching remotely,
// guaranteeing zero redundant REST calls or duplicate WebSocket streams.
func (a *application) existingBarsSnapshot(symbol, interval string, replayAt int64) ([]market.Bar, bool) {
	strict:=false
	if a.waveFeed==nil {
		if _,ok:=a.barFeed(symbol).(market.ChartFeed);ok{
			strict=true
			if a.waveHubSourceBlocked(symbol){return nil,false}
			if waveAdjustmentFor(a,symbol,interval)!=waveAdjustmentFor(a,symbol,a.interval){return nil,false}
		}
	}
	usable:=func(c *cell)bool{
		if !strict{return true}
		if c==nil||c.marketSource==nil||c.marketSource.source!=market.ChartHub||
			!c.marketSource.endpointCurrent()||(c.share!=nil&&c.share.marketSource.Load()!=c.marketSource){return false}
		if primary:=a.waveAppliedEpoch(symbol,a.interval);primary!=nil{
			return primary.endpoint.Same(c.marketSource.endpoint)
		}
		return c.marketSource.endpoint==nil
	}
	if a.symbol==symbol&&a.interval==interval&&!usable(a.cell){return nil,false}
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
			if peer != nil && !peer.loading && len(peer.bars) > 0 && !peer.replay.active && usable(peer) {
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
	if err := ctx.Err(); err != nil {
		return waveBarEntry{observedAt: now, err: err.Error()}
	}
	if feed == nil {
		return waveBarEntry{observedAt: now, err: "no market feed available"}
	}
	startedWall := time.Now()
	for {
		m.mu.Lock()
		m.ensureLifecycleLocked()
		if m.closed || m.ctx.Err() != nil {
			m.mu.Unlock()
			return waveBarEntry{observedAt: now, err: "wave data manager closed"}
		}
		epoch := m.currentEpochLocked(key.Symbol)
		if key.ReplayAt == 0 {
			if ent, ok := m.barsLRU.get(key); ok {
				if !ent.fetchedAt.IsZero() && now.Sub(ent.fetchedAt) < ttl {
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
			if call.epoch != epoch {
				delete(m.inflight, key)
			} else {
				call.waiters++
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
		}
		sharedCtx, cancel := sharedWaveContext(m.ctx)
		call := &waveInflightCall{done: make(chan struct{}), epoch: epoch, waiters: 1, cancel: cancel}
		m.inflight[key] = call
		m.mu.Unlock()
		go m.fetchAndCacheBars(sharedCtx, feed, key, endMs, limit, ivMs, ttl, now, startedWall, call)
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

func sharedWaveContext(root context.Context) (context.Context, context.CancelFunc) {
	if root == nil {
		root = context.Background()
	}
	parent := context.WithoutCancel(root)
	if err := root.Err(); err != nil {
		ctx, cancel := context.WithCancel(parent)
		cancel()
		return ctx, cancel
	}
	// Cancel when root closes without inheriting any caller deadline.
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	go func() {
		select {
		case <-root.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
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
	startedWall time.Time,
	call *waveInflightCall,
) waveBarEntry {
	defer func() {
		if r := recover(); r != nil {
			completed := now.Add(max(time.Duration(0), time.Since(startedWall)))
			errMsg := fmt.Sprintf("feed panic: %v", r)
			call.entry = waveBarEntry{observedAt: completed, err: errMsg}
			m.mu.Lock()
			if !m.closed && m.currentEpochLocked(key.Symbol)==call.epoch && m.inflight[key]==call {
				m.failures.put(key, waveFailure{err: errMsg, failedAt: completed, expiresAt: completed.Add(waveFailureBackoff)})
			}
			m.mu.Unlock()
		}
		m.mu.Lock()
		if m.inflight[key] == call {
			delete(m.inflight, key)
		}
		call.finished = true
		call.cancel()
		close(call.done)
		m.mu.Unlock()
	}()

	if feed == nil {
		call.entry = waveBarEntry{observedAt: now, err: "no market feed available"}
		return call.entry
	}

	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		call.entry = waveBarEntry{observedAt: now, err: ctx.Err().Error()}
		return call.entry
	}

	// The opt-in retry budget is shared by this logical daily history read.
	if pinned,ok:=feed.(market.PinnedHistory);ok&&pinned.Source==market.ChartHub&&key.Interval=="1d" {
		ctx=market.WithHistoryPageRecovery(ctx)
	}
	var bars []market.Bar
	var err error
	if pinned,ok:=feed.(market.PinnedHistory);ok&&pinned.Source==market.ChartHub&&key.RecentOnly&&key.Interval=="1d"&&endMs==0{
		// Require an independently fetched vendor seed, not a live/cache
		// window that could have incomplete historical coverage.
		bars,err=pinned.WithChartLowPriority(true).FreshKlines(market.WithDemandReason(pinned.Endpoint.Context(ctx),market.DemandWave),key.Symbol,key.Interval,limit)
	}else{bars,err=feed.Klines(market.WithDemandReason(ctx,market.DemandWave),key.Symbol,key.Interval,endMs,limit)}
	completed := now.Add(max(time.Duration(0), time.Since(startedWall)))
	if err != nil {
		msg := err.Error()
		if _, pinned := feed.(market.PinnedHistory); pinned {
			msg = waveHubHistoryDiagnostic(err)
		}
		call.entry = waveBarEntry{observedAt: completed, err: msg}
		if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			m.mu.Lock()
			if !m.closed && m.currentEpochLocked(key.Symbol)==call.epoch && m.inflight[key]==call {
				m.failures.put(key, waveFailure{err: msg, failedAt: completed, expiresAt: completed.Add(waveHistoryFailureDelay(key,msg))})
			}
			m.mu.Unlock()
		}
		return call.entry
	}
	raw := marketBarsToWaveRawForSession(bars, ivMs, "feed", wave.CalendarForSymbol(key.Symbol), key.Session, key.Interval)
	ent := waveBarEntry{bars: raw, observedAt: completed, fetchedAt: completed}
	call.entry = ent

	m.mu.Lock()
	if !m.closed && m.currentEpochLocked(key.Symbol) == call.epoch && m.inflight[key]==call {
		m.barsLRU.put(key, ent)
		m.failures.delete(key)
	} else {
		call.entry = waveBarEntry{observedAt: completed, err: "wave input invalidated during fetch"}
		ent = call.entry
	}
	m.mu.Unlock()
	return ent
}

// Recover only the exact safe diagnostic from a vendor-rejected daily page.
// Transport errors, auth, quota, endpoint retirement and arbitrary messages
// do not trigger this reduced-history request.
func waveCanRecoverRecentDaily(err string)bool{
	code,_,_:=strings.Cut(err," | ")
	return code=="HTTP 502 INVALID_VENDOR_CANDLES"
}
const waveRecentDailyLimit=500

// Verify the closed suffix against the existing exchange calendar. Do not
// stitch across a missing trading date, infer holidays, or use forming bars.
// No source row is repaired, synthesized or silently skipped.
func waveRecentDailyWindow(raw []wave.RawBar,calendar string,asOf time.Time)([]wave.RawBar,bool){
	bars,reason:=waveRecentDailyWindowDiagnostic(raw,calendar,asOf)
	return bars,reason==""
}
func waveRecentDailyWindowDiagnostic(raw []wave.RawBar,calendar string,asOf time.Time)([]wave.RawBar,string){
	bars,_,reason:=waveRecentDailySuffix(raw,calendar,asOf,false)
	return bars,reason
}
func waveRecentDailySuffix(raw []wave.RawBar,calendar string,asOf time.Time,allowTrim bool)([]wave.RawBar,string,string){
	cal:=wave.LookupCalendar(calendar)
	if cal.Loc==nil||asOf.IsZero(){return nil,"","RECENT_CALENDAR_UNVERIFIED"}
	if len(raw)==0{return nil,"","RECENT_EMPTY"}
	closed:=make([]wave.RawBar,0,len(raw))
	for _,b:=range raw{
		if b.CloseTime<=0{return nil,"","RECENT_BAR_CLOSE_UNVERIFIED"}
		if b.Volume<0{return nil,"","RECENT_INVALID_OHLCV"}
		if b.CloseTime<=asOf.UnixMilli(){closed=append(closed,b)}
	}
	if len(closed)<60{return nil,"","RECENT_TOO_SHORT"}
	normalized,q:=wave.NormalizeBars(closed,false,cal.Loc)
	if len(normalized)!=len(closed)||q.InvalidDropped!=0||q.DuplicateDropped!=0||q.OutOfOrderFixed!=0{return nil,"","RECENT_INVALID_ROWS"}
	var prev time.Time
	start:=0
	lastGap:=""
	for idx,b:=range normalized{
		u:=time.UnixMilli(b.Time).UTC()
		day:=time.Date(u.Year(),u.Month(),u.Day(),12,0,0,0,cal.Loc)
		status:=cal.SessionStatus(day)
		if status!=wave.SessionOpen&&status!=wave.SessionHalfDay{return nil,"","RECENT_CALENDAR_UNVERIFIED"}
		if !prev.IsZero(){
			for next:=prev.AddDate(0,0,1);next.Before(day);next=next.AddDate(0,0,1){
				status:=cal.SessionStatus(next)
				if status!=wave.SessionClosedWeekend&&status!=wave.SessionClosedHoliday{
					if status!=wave.SessionOpen&&status!=wave.SessionHalfDay{return nil,"","RECENT_CALENDAR_UNVERIFIED"}
					lastGap=next.Format("2006-01-02")
					if !allowTrim{return nil,"","RECENT_GAP "+lastGap}
					start=idx
				}
			}
		}
		prev=day
	}
	now:=asOf.In(cal.Loc)
	today:=time.Date(now.Year(),now.Month(),now.Day(),12,0,0,0,cal.Loc)
	for next:=prev.AddDate(0,0,1);!next.After(today);next=next.AddDate(0,0,1){
		status:=cal.SessionStatus(next)
		if status==wave.SessionClosedWeekend||status==wave.SessionClosedHoliday{continue}
		if status!=wave.SessionOpen&&status!=wave.SessionHalfDay{return nil,"","RECENT_CALENDAR_UNVERIFIED"}
		window,ok:=cal.SessionWindowFor(next)
		if !ok{return nil,"","RECENT_CALENDAR_UNVERIFIED"}
		if !window.Close.After(asOf){return nil,"","RECENT_STALE "+next.Format("2006-01-02")}
	}
	if len(closed)-start<60{
		if lastGap!=""{return nil,"","RECENT_SUFFIX_TOO_SHORT "+lastGap}
		return nil,"","RECENT_TOO_SHORT"
	}
	return closed[start:],lastGap,""
}

func waveRecentDailyLabel(b wave.RawBar,calendar string)string{
	at:=time.UnixMilli(b.Time)
	if b.Time%86_400_000==0{return at.UTC().Format("2006-01-02")}
	return at.In(wave.LookupCalendar(calendar).Loc).Format("2006-01-02")
}

// Historical vendor rejections do not depend on a newly closed intraday
// bar. Keep them in the existing bounded failure LRU by data identity.
func waveHistoryFailureDelay(key waveBarKey,msg string)time.Duration{
	if key.Interval=="1d"&&key.ReplayAt==0&&waveCanRecoverRecentDaily(msg){return waveVendorFailureBackoff}
	return waveFailureBackoff
}
func wavePanelFailureKey(symbol,session,adjustment,source string)waveBarKey{
	return waveBarKey{Symbol:symbol,Interval:"1d",Session:session,Adjustment:adjustment,DataSource:source,PanelFailure:true}
}
func wavePanelFailureDelay(msg string)time.Duration{
	// A failed recovery can also be a transient timeout; keep that gate
	// shorter than an explicit validation or continuity failure.
	for _,line:=range strings.Split(msg,"\n")[1:]{
		_,reason,ok:=strings.Cut(line,": ")
		if ok&&(strings.HasPrefix(reason,"RECENT_")||waveCanRecoverRecentDaily(reason)){return waveVendorFailureBackoff}
	}
	return wavePanelTransientBackoff
}
func (m *waveDataManager) rememberPanelFailure(key waveBarKey,msg string,now time.Time){
	if m==nil{return}
	m.mu.Lock();defer m.mu.Unlock()
	if m.closed{return}
	// Never extend an existing gate on a repeated cached error.
	if old,ok:=m.failures.get(key);ok&&now.Before(old.expiresAt){return}
	m.failures.put(key,waveFailure{err:msg,failedAt:now,expiresAt:now.Add(wavePanelFailureDelay(msg))})
}
func (m *waveDataManager) panelFailure(key waveBarKey,now time.Time)(waveFailure,bool){
	if m==nil{return waveFailure{},false}
	m.mu.Lock();defer m.mu.Unlock()
	f,ok:=m.failures.get(key)
	if !ok{return waveFailure{},false}
	if !now.Before(f.expiresAt){m.failures.delete(key);return waveFailure{},false}
	return f,true
}
func waveSameDailyIdentity(a,b waveBarKey)bool{
	return a.Symbol==b.Symbol&&a.Interval=="1d"&&b.Interval=="1d"&&a.Session==b.Session&&a.Adjustment==b.Adjustment&&a.DataSource==b.DataSource&&a.ReplayAt==0&&b.ReplayAt==0
}
// Explicit retry clears only this daily failure scope, not other symbols,
// live chart data or complete analysis caches. A short minimum interval
// and existing singleflight still prevent retry-button bursts.
func(m *waveDataManager) retryPanelDaily(key waveBarKey,now time.Time)bool{
	if m==nil{return true}
	m.mu.Lock();defer m.mu.Unlock()
	for k,e:=range m.failures.items{
		if waveSameDailyIdentity(k,key){
			f:=e.Value.(waveLRUEntry[waveBarKey,waveFailure]).val
			if now.Before(f.failedAt.Add(waveFailureBackoff)){return false}
		}
	}
	for k:=range m.failures.items{if waveSameDailyIdentity(k,key){m.failures.delete(k)}}
	for k:=range m.barsLRU.items{if k.RecentOnly&&waveSameDailyIdentity(k,key){m.barsLRU.delete(k)}}
	return true
}
