package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// v3ChartFeed is a cache-first ordinary chart adapter. Only the shared
// chart loader may invoke explicitly authorized empty-cache auto-fill.
type v3ChartFeed struct {
	owner                      *v3feed.LocalOwner
	fallback                   market.Feed // only ordinary desktop routes set this
	base, token                string
	lanCA, lanToken            string
	expectedScope, expectedPin string // optional owner preconditions; pin used by Doctor only
	extended                   bool
	intradayAdjustment         string // empty/none: raw; forward: optional retrospective
	websocket                  bool
	historyDays                string
	dailyHistoryDays           string
}

func newV3ChartFeed(extended bool) v3ChartFeed {
	base := strings.TrimSpace(os.Getenv("OPENBAR_V3_HUB_URL"))
	if base == "" {
		base = "http://127.0.0.1:44131"
	}
	return v3ChartFeed{base: base, token: os.Getenv("LB_HUB_TOKEN"), lanCA: os.Getenv("OPENBAR_V3_LAN_CA_FILE"), lanToken: os.Getenv("OPENBAR_V3_LAN_TOKEN"), expectedScope: os.Getenv("OPENBAR_V3_EXPECTED_SCOPE"), extended: extended, intradayAdjustment: os.Getenv("OPENBAR_V3_INTRADAY_ADJUSTMENT"), websocket: os.Getenv("OPENBAR_V3_REVISION_TRANSPORT") == "ws", historyDays: os.Getenv("OPENBAR_V3_HISTORY_DAYS"), dailyHistoryDays: os.Getenv("OPENBAR_V3_DAILY_HISTORY_DAYS")}
}

func (a *application) chartV3Feed(extended bool) v3ChartFeed {
	v := newV3ChartFeed(extended)
	v = configuredV3Feed(v, a.set, os.Getenv("OPENBAR_V3_HUB_URL"))
	if v3NativeDesktopSelected(a.set, a.v3LocalChild, os.Getenv("OPENBAR_V3_HUB_URL")) {
		v.owner = a.v3NativeOwner
		if v.owner == nil {
			v.owner = a.v3NativeRestartOwner
		}
		if v.owner == nil {
			v.owner = v3feed.UnavailableLocalOwner()
		}
	}
	if v.owner != nil {
		v.base, v.token, v.lanCA, v.lanToken = "", "", "", ""
		v.expectedScope = v.owner.Scope()
		// Preserve the requested session. The ordinary chart loader must
		// reject unsupported Native ETH rather than substitute RTH rows.
	}
	return v
}
func (a *application) useV3Hub(sym string) bool {
	return !a.set.HubOff && !a.set.HubV2 && (market.IsUSStock(sym) || market.IsEastmoney(sym))
}

func (a *application) v3SnapshotChart() bool {
	if a.share == nil {
		return false
	}
	_, ok := a.share.feed.(v3ChartFeed)
	return ok
}

func (v v3ChartFeed) FeedSource() string {
	if v.owner != nil {
		return "Longbridge Hub V3 Native (cache, not live)"
	}
	if v.websocket {
		return "Longbridge Hub V3 (cache, WS revisions, not live)"
	}
	return "Longbridge Hub V3 (cache, HTTP revisions, not live)"
}

var _ market.Feed = v3ChartFeed{}

func v3ChartSymbol(sym string) (string, error) {
	ex, code, ok := strings.Cut(sym, ":")
	if !ok || code == "" {
		return "", v3feed.ErrInvalid
	}
	switch ex {
	case "US":
		return strings.ReplaceAll(code, "-", ".") + ".US", nil
	case "HKEX":
		code = strings.TrimLeft(code, "0")
		if code != "" {
			return code + ".HK", nil
		}
	case "SSE", "SZSE":
		// Conservative ordinary A-share stock code families. Do not map
		// known indices, funds or B-share families to stock factors.
		in, valid := market.InstrumentOf(sym)
		if !valid || in.Index || len(code) != 6 || strings.Trim(code, "0123456789") != "" {
			break
		}
		prefix := code[:3]
		if ex == "SSE" && slices.Contains([]string{"600", "601", "603", "605", "688"}, prefix) {
			return code + ".SH", nil
		}
		if ex == "SZSE" && slices.Contains([]string{"000", "001", "002", "003", "300", "301"}, prefix) {
			return code + ".SZ", nil
		}
	}
	return "", errors.New("Hub V3 snapshot supports US/HK and supported SH/SZ stock codes only; explicitly select V2 for other instruments")
}

const (
	v3ChartPollInterval = 30 * time.Second
	v3ChartMaxPolls     = 120
	v3ChartMaxPages     = 4
)

// A session holds one admitted factor pin and range at a time. Revision
// drains and explicitly enabled factor rollovers replace them atomically.
type v3ChartSession struct {
	client                                    v3feed.ChartClient
	prior                                     v3feed.Checkpoint
	factor                                    []byte
	pin                                       string
	expectedPin                               string
	limit                                     int
	interval                                  string
	days                                      int
	websocket                                 bool
	rawMinute                                 bool
	rawDaily                                  bool
	incrementalRawRoll                        bool // default on; explicit full-window rollback
	rawRecoveryAttempts, rawRecoverySuccesses int
	rawRecoveryLast                           time.Time
}

var errV3ChartScope = errors.New("Hub V3 factor dataset does not match expected owner scope")
var errV3ChartPin = errors.New("Hub V3 factor record does not match expected SHA-256")

func (v v3ChartFeed) open(ctx context.Context, sym, iv string, end int64, limit int) (*v3ChartSession, error) {
	if v.intradayAdjustment != "" && v.intradayAdjustment != "none" && v.intradayAdjustment != "forward" {
		return nil, v3feed.ErrInvalid
	}
	if len(v.expectedScope) > 128 || strings.ContainsAny(v.expectedScope, "\r\n\x00") {
		return nil, v3feed.ErrInvalid
	}
	if (v3ChartMinutes(iv) == 0 && !v3NativeChartPeriod(iv)) || end != 0 || limit < 1 || limit > 10000 {
		return nil, errors.New("Hub V3 cache requires a supported regular intraday or boundary-validated native interval and no history paging; use explicit V2 for other modes")
	}
	days, e := v3ChartDaysForPeriod(v.historyDays, v.dailyHistoryDays, iv)
	if e != nil {
		return nil, e
	}
	symbol, e := v3ChartSymbol(sym)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if v.owner != nil {
		if e := v.owner.HistoryReady(); e != nil {
			return nil, e
		}
	}
	c, e := v.marketClient(10000)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	period := "1m"
	if v3NativeChartPeriod(iv) {
		period = iv
	}
	session := "regular"
	if v.extended && market.IsUSStock(sym) && period == "1m" {
		session = "all"
	}
	if period == "1m" && v.intradayAdjustment != "forward" {
		if v.expectedPin != "" {
			return nil, errV3ChartPin
		}
		incremental, e := rawRollMode(os.Getenv("OPENBAR_V3_INCREMENTAL_RAW_ROLL"))
		if e != nil {
			return nil, e
		}
		now := time.Now()
		i := rawMinuteWindow(days, now)
		d := v3feed.Dataset{Symbol: symbol, Period: period, Session: session, Adjustment: "none", Source: "longbridge", Basis: "date-v1", Scope: v.expectedScope}
		p, e := c.LoadRawMinute(ctx, d, i)
		if e != nil {
			return nil, e
		}
		if e = v3feed.ValidateRawMinuteCheckpoint(p, time.Now()); e != nil {
			return nil, e
		}
		ok = true
		return &v3ChartSession{client: c, prior: p, limit: limit, interval: iv, days: days, websocket: v.websocket, rawMinute: true, incrementalRawRoll: incremental}, nil
	}
	// Native desktop daily charts use explicitly labelled unadjusted
	// provider bars unless forward adjustment was explicitly requested.
	// Never synthesize a factor or fallback after a factor error.
	if v.owner != nil && period == "1d" && v.intradayAdjustment != "forward" && v.expectedPin == "" {
		d := v3feed.Dataset{Symbol: symbol, Period: period, Session: session, Adjustment: "none", Source: "longbridge", Basis: "date-v1", Scope: v.expectedScope}
		p, err := c.Load(ctx, d, rawMinuteWindow(days, time.Now()))
		if err != nil {
			return nil, err
		}
		if err = v3feed.ValidateRawDailyCheckpoint(p, time.Now()); err != nil {
			return nil, err
		}
		ok = true
		return &v3ChartSession{client: c, prior: p, limit: limit, interval: iv, days: days, rawDaily: true}, nil
	}
	raw, pin, e := c.FetchFactorRecordForSession(ctx, symbol, period, session)
	if e != nil {
		return nil, e
	}
	if v.expectedPin != "" && pin != v.expectedPin {
		return nil, errV3ChartPin
	}
	d, i, e := v3feed.ResolveForwardWindow(raw, pin, v3feed.Dataset{Symbol: symbol, Period: period, Session: session, Adjustment: "none", Source: "longbridge", Basis: "date-v1"}, days, time.Now())
	if e != nil {
		return nil, e
	}
	if v.expectedScope != "" && d.Scope != v.expectedScope {
		return nil, errV3ChartScope
	}
	p, e := c.Load(ctx, d, i)
	if e != nil {
		return nil, e
	}
	ok = true
	return &v3ChartSession{client: c, prior: p, factor: raw, pin: pin, expectedPin: v.expectedPin, limit: limit, interval: iv, days: days, websocket: v.websocket}, nil
}

func (s *v3ChartSession) bars(ctx context.Context, p v3feed.Checkpoint) ([]market.Bar, error) {
	if s.rawMinute {
		return s.rawBars(ctx, p, time.Now())
	}
	if s.rawDaily {
		return s.rawDailyBars(ctx, p, time.Now())
	}
	proj, e := v3feed.ProjectSnapshot(ctx, p, s.factor, s.pin, time.Now())
	if e != nil {
		return nil, e
	}
	bars, ends, e := v3NativeBars(proj)
	if e != nil {
		return nil, e
	}
	if v3NativeChartPeriod(s.interval) {
		if p.Dataset.Period != s.interval {
			return nil, v3feed.ErrInvalid
		}
	} else {
		if p.Dataset.Period != "1m" {
			return nil, v3feed.ErrInvalid
		}
		bars, e = aggregateV3ChartBars(bars, ends, s.interval, proj.AsOf)
		if e != nil {
			return nil, e
		}
	}
	if len(bars) == 0 {
		return nil, errors.New("Hub V3 has no cached rows in the registered factor range")
	}
	return slices.Clone(bars[max(0, len(bars)-s.limit):]), ctx.Err()
}

func (s *v3ChartSession) poll(ctx context.Context) ([]market.Bar, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if s.rawMinute && time.Now().UnixMilli()/60000*60000 >= s.prior.Interval.End {
		return s.rollRawMinute(ctx, time.Now())
	}
	if s.websocket {
		u, e := s.client.DrainRevisions(ctx, s.prior, v3ChartMaxPages)
		if e != nil {
			return nil, false, e
		}
		var bars []market.Bar
		if u.Invalidate {
			bars, e = s.bars(ctx, u.Checkpoint)
			if e != nil {
				return nil, false, e
			}
		}
		if e = ctx.Err(); e != nil {
			return nil, false, e
		}
		s.prior = u.Checkpoint
		return bars, u.Invalidate, nil
	}
	next := s.prior
	changed := false
	for k := 0; k < v3ChartMaxPages; k++ {
		u, e := s.client.Poll(ctx, next)
		if e != nil {
			return nil, false, e
		}
		next = u.Checkpoint
		changed = changed || u.Invalidate
		if u.More {
			continue
		}
		if e = ctx.Err(); e != nil {
			return nil, false, e
		}
		var bars []market.Bar
		if changed {
			bars, e = s.bars(ctx, next)
			if e != nil {
				return nil, false, e
			}
		}
		s.prior = next
		return bars, changed, nil
	}
	return nil, false, errors.New("Hub V3 revision drain limit reached; reopen chart for a new snapshot")
}

func (v v3ChartFeed) Klines(ctx context.Context, sym, iv string, end int64, limit int) ([]market.Bar, error) {
	s, e := v.open(ctx, sym, iv, end, limit)
	if e != nil {
		return nil, e
	}
	defer s.client.Close()
	return s.bars(ctx, s.prior)
}

func (v v3ChartFeed) Stream(ctx context.Context, _ string, _ string, _ func(market.Bar, bool, int64)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (v v3ChartFeed) Watch(ctx context.Context, _ []string, _ func(market.Ticker)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (v v3ChartFeed) Symbols(ctx context.Context, symbols ...string) ([]market.Symbol, error) {
	if v.fallback != nil {
		return v.fallback.Symbols(ctx, symbols...)
	}
	return nil, errors.New("Hub V3 cache does not serve symbol metadata")
}

// Adopt a whole validated projection; do not run legacy live append, alert
// seeding, gap recovery or history paging. On a correction, revoke pending
// derived analysis and replay before replacing every subscribed cell.
func (a *application) publishV3Chart(ctx context.Context, f *sharedFeed, v v3ChartFeed, bars []market.Bar, e error, basis ...*v3feed.QuotePreviewBasis) {
	if ctx.Err() != nil {
		return
	}
	a.post(func() {
		if ctx.Err() != nil || a.feeds[f.key] != f {
			return
		}
		f.v3QuoteBasis = nil
		f.v3Provisional = v3feed.DisplayTicket{}
		if e == nil && len(basis) == 1 {
			f.v3QuoteBasis = basis[0]
		}
		f.v3Bars = slices.Clone(bars)
		if e != nil {
			f.v3Bars = nil
		}
		if len(f.cells) > 0 && (f.cells[0].interval == "1h" || f.cells[0].interval == "1d") {
			a.invalidateWaveInputs(f.cells[0].symbol, f.cells[0].interval)
		}
		a.each(f, func() {
			var first int64
			if old := a.live(); len(old) > 0 {
				first = old[0].T
				if e != nil {
					a.v3StaleBars = slices.Clone(old)
				}
			}
			a.cancelCellWaveRequests()
			a.resetWaveReplayState()
			a.gen++
			clear(a.series)
			a.replay, a.glide = replayState{}, glide{}
			a.loading = false
			a.atStart = true
			a.streamSource = v.FeedSource()
			if (v3ChartMinutes(a.interval) > 0 || (v.owner != nil && a.interval == "1d" && v.expectedPin == "")) && v.intradayAdjustment != "forward" {
				a.streamSource += "; raw (no adjustment)"
			} else {
				a.streamSource += "; forward adjusted"
			}
			if v.owner != nil && market.IsUSStock(a.symbol) && v3ChartMinutes(a.interval) > 0 {
				a.streamSource += "; regular session only"
			} else if a.eth() {
				a.streamSource += "; all-session coverage unknown"
			}
			if e != nil {
				a.bars = nil
				a.err = shorten(errText(e), 160)
				a.shown, a.scale = prices{}, prices{}
				a.drag = dragNone
				return
			}
			a.v3StaleBars = nil
			a.err = ""
			start := v3ChartWindowStart(bars, first)
			a.bars = slices.Clone(bars[start:])
			a.atStart = start == 0
		})
		if e != nil {
			delete(a.feeds, f.key)
		}
	})
}

func (s *v3ChartSession) quoteBasis() *v3feed.QuotePreviewBasis {
	if s.rawDaily {
		return nil
	}
	if s.rawMinute {
		b, _ := v3feed.NewRawQuotePreviewBasis(s.prior, time.Now())
		return b
	}
	b, _ := v3feed.NewQuotePreviewBasis(s.prior, s.factor, s.pin, time.Now())
	return b
}

func (a *application) loadV3ChartSnapshot(ctx context.Context, f *sharedFeed, v v3ChartFeed, sym, iv string) error {
	if nativeDesktopSessionUnsupported(v, sym, iv) {
		return errNativeDesktopETH
	}
	s, e := v.open(ctx, sym, iv, 0, 10000)
	if e != nil {
		return e
	}
	defer s.client.Close()
	policy := v.autoSyncPolicy()
	gate := &chartAutoSyncGate
	if v.owner != nil {
		gate = &nativeChartAutoSyncGate
	}
	var refreshErr error
	if len(s.prior.Bars) == 0 {
		if e = s.fillEmptyCache(ctx, policy, gate); e != nil {
			return e
		}
	} else {
		refreshErr = s.refreshCachePlan(ctx, policy, gate, v.owner != nil || os.Getenv("OPENBAR_V3_ALLOW_GAP_SYNC") == "1")
	}
	bars, e := s.bars(ctx, s.prior)
	if e != nil {
		return e
	}
	if len(bars) == 0 {
		return errors.New("Hub V3 has no cached candles")
	}
	if nativeDesktopMinuteStale(v, sym, s, time.Now()) {
		return errNativeDesktopStale
	}
	a.publishV3Chart(ctx, f, v, bars, nil, s.quoteBasis())
	if refreshErr != nil {
		a.post(func() {
			if ctx.Err() != nil || a.feeds[f.key] != f {
				return
			}
			a.each(f, func() { a.streamSource += "; optional cache refresh unavailable" })
		})
	}
	lastPublished := bars
	rollEnabled := os.Getenv("OPENBAR_V3_ALLOW_FACTOR_ROLL") == "1"
	// Separate finite local read cadence. No extra goroutine, provider
	// request, implicit subscription, or automatic reconnect.
	historyTick := time.NewTicker(v3ChartPollInterval)
	defer historyTick.Stop()
	var provisionalTick <-chan time.Time
	var state v3feed.ProvisionalState
	var reads int
	var provisionalEvents <-chan v3feed.ProvisionalState
	if os.Getenv("OPENBAR_V3_ALLOW_PROVISIONAL_DISPLAY") == "1" && s.rawMinute && iv == "1m" && s.prior.Dataset.Session == "regular" && strings.HasSuffix(s.prior.Dataset.Symbol, ".US") {
		switch os.Getenv("OPENBAR_V3_PROVISIONAL_TRANSPORT") {
		case "", "sse":
			var stop func()
			provisionalEvents, stop = startProvisionalSSE(ctx, v, s.prior.Dataset, &f.v3ProvisionalRevoked, func() { a.publishProvisionalTicket(ctx, f, v3feed.DisplayTicket{}) })
			defer stop()
		case "http":
			t := time.NewTicker(5 * time.Second)
			defer t.Stop()
			provisionalTick = t.C
		}
	}
	defer a.publishProvisionalTicket(ctx, f, v3feed.DisplayTicket{})
	nativeRefresh := v.owner != nil && s.rawMinute && policy.allowed && s.prior.Dataset.Session == "regular"
	nextRefresh := time.Now().Add(time.Minute)
	for k := 0; nativeRefresh || k < v3ChartMaxPolls; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case state, ok := <-provisionalEvents:
			if !ok {
				provisionalEvents = nil
			}
			ticket, _ := state.Ticket(s.prior, time.Now())
			a.publishProvisionalTicket(ctx, f, ticket)
			continue
		case <-provisionalTick:
			reads++
			ticket, err := s.readProvisionalTicket(ctx, &state)
			a.publishProvisionalTicket(ctx, f, ticket)
			if err != nil || reads >= 720 {
				provisionalTick = nil
				a.publishProvisionalTicket(ctx, f, v3feed.DisplayTicket{})
			}
			continue
		case <-historyTick.C:
			k++
		}
		if !s.rawMinute && !s.rawDaily && rollEnabled && v3ShouldRollFactor(s.prior.Dataset.Period, k) {
			rolled, changed, err := s.rollFactor(ctx)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				a.post(func() {
					if ctx.Err() != nil || a.feeds[f.key] != f {
						return
					}
					a.each(f, func() { a.streamSource = v.FeedSource() + "; factor rollover rejected, prior pin retained" })
				})
			} else if changed {
				a.publishV3Chart(ctx, f, v, rolled, nil, s.quoteBasis())
				lastPublished = rolled
				// The replacement snapshot includes all events up to its
				// cursor; resume the normal drain on the next tick.
				continue
			}
		}
		now := time.Now()
		if nativeRefresh && !now.Before(nextRefresh) {
			nextRefresh = now.Add(time.Minute)
			// Refresh failures are independent of cache validity. Keep
			// the last validated chart and retry on the next bounded tick.
			_ = refreshNativeMinute(ctx, s, gate, now)
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		before := s.prior
		recoveries := s.rawRecoverySuccesses
		bars, changed, e := s.poll(ctx)
		if e != nil {
			return e
		}
		if nativeDesktopMinuteStale(v, sym, s, time.Now()) {
			return errNativeDesktopStale
		}
		if changed {
			basis := s.quoteBasis()
			if s.rawMinute && v3RawRefreshUnchanged(before, s.prior, lastPublished, bars) {
				a.refreshV3QuoteBasis(ctx, f, basis)
			} else {
				a.publishV3Chart(ctx, f, v, bars, nil, basis)
				lastPublished = bars
			}
		}
		if s.rawRecoverySuccesses > recoveries {
			a.post(func() {
				if ctx.Err() != nil || a.feeds[f.key] != f {
					return
				}
				a.each(f, func() { a.streamSource += "; raw window recovered from local snapshot" })
			})
		}
	}
	a.post(func() {
		if ctx.Err() != nil || a.feeds[f.key] != f {
			return
		}
		f.v3QuoteBasis = nil
		f.v3Provisional = v3feed.DisplayTicket{}
		a.each(f, func() { a.streamSource += "; refresh budget exhausted, reopen chart" })
	})
	return nil
}

// Parse before any HTTP call. The setting is an elapsed-day upper bound,
// not a guarantee of cache coverage or a provider history request.
func v3ChartHistoryDays(raw string) (int, error) {
	if raw == "" {
		return 7, nil
	}
	d, e := strconv.Atoi(raw)
	if e != nil || d < 1 || d > 31 || strconv.Itoa(d) != raw {
		return 0, errors.New("OPENBAR_V3_HISTORY_DAYS must be an integer from 1 to 31")
	}
	return d, nil
}

// Preserve the existing minute setting. A separate daily setting enables
// a wider cache-only request without changing minute or provider budgets.
func v3ChartDaysForPeriod(history, daily, iv string) (int, error) {
	if !v3NativeChartPeriod(iv) {
		return v3ChartHistoryDays(history)
	}
	if daily == "" {
		if iv == "1w" || iv == "1M" {
			return 730, nil
		}
		if history == "" {
			return 31, nil
		}
		return v3ChartHistoryDays(history)
	}
	n, e := strconv.Atoi(daily)
	if e != nil || n < 1 || n > 730 || strconv.Itoa(n) != daily {
		return 0, errors.New("OPENBAR_V3_DAILY_HISTORY_DAYS must be an integer from 1 to 730")
	}
	return n, nil
}

func v3NativeChartPeriod(iv string) bool { return iv == "1d" || iv == "1w" || iv == "1M" }
