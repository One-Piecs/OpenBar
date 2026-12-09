package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"candle/market/v3feed"
)

const autoSyncMaxAttempts = 4
const autoSyncMinInterval = time.Minute
const autoSyncMaxSpan = int64(7 * 24 * time.Hour / time.Millisecond)

type autoSyncPolicy struct {
	allowed bool
	scope   string
}

func chartAutoSyncPolicy() autoSyncPolicy {
	return autoSyncPolicy{os.Getenv("OPENBAR_V3_ALLOW_AUTO_SYNC") == "1", os.Getenv("OPENBAR_V3_AUTO_SYNC_SCOPE")}
}

type autoSyncKey struct {
	dataset  v3feed.Dataset
	interval v3feed.Interval
}
type autoSyncFlight struct {
	done chan struct{}
	err  error
}
type autoSyncGate struct {
	mu          sync.Mutex
	attempts    int
	rolling     bool
	windowStart time.Time
	last        time.Time
	active      *autoSyncFlight
	key         autoSyncKey
	seen        map[autoSyncKey]bool
	datasetLast map[v3feed.Dataset]time.Time
}

var chartAutoSyncGate autoSyncGate

// Native admission is still bounded, but the development lifetime cap
// must not permanently exhaust a desktop session after four charts.
var nativeChartAutoSyncGate = autoSyncGate{rolling: true}

const nativeSyncWindow = 30 * time.Second

func (v v3ChartFeed) autoSyncPolicy() autoSyncPolicy {
	if v.owner == nil {
		return chartAutoSyncPolicy()
	}
	return autoSyncPolicy{allowed: v.owner.HistoryReady() == nil, scope: v.owner.Scope()}
}

// A single process-wide mutation lane. Identical in-flight requests join;
// different keys are rejected while occupied, rather than silently queued.
// Every admitted attempt counts, including cancellation or a failed receipt.
func (g *autoSyncGate) run(ctx context.Context, key autoSyncKey, now time.Time, fn func() error) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	g.mu.Lock()
	if g.active != nil && g.key == key {
		f := g.active
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-f.done:
			return f.err
		}
	}
	if g.rolling && g.active == nil && (g.windowStart.IsZero() || now.Sub(g.windowStart) >= nativeSyncWindow) {
		g.windowStart = now
		g.attempts = 0
		g.seen = nil
		for d, last := range g.datasetLast {
			if now.Sub(last) >= autoSyncMinInterval {
				delete(g.datasetLast, d)
			}
		}
	}
	cooling := !g.last.IsZero() && now.Sub(g.last) < autoSyncMinInterval
	if g.rolling {
		// The Engine enforces its own cross-symbol quota. A different
		// symbol may use the next slot immediately; the same dataset
		// still cannot refresh repeatedly by changing its range.
		last := g.datasetLast[key.dataset]
		cooling = !last.IsZero() && now.Sub(last) < autoSyncMinInterval
	}
	if g.active != nil || g.attempts >= autoSyncMaxAttempts || g.seen[key] || cooling {
		g.mu.Unlock()
		return errors.New("V3 auto-sync local budget or duplicate request; use explicit sync if needed")
	}
	if g.seen == nil {
		g.seen = map[autoSyncKey]bool{}
	}
	g.seen[key] = true
	if g.rolling {
		if g.datasetLast == nil {
			g.datasetLast = make(map[v3feed.Dataset]time.Time)
		}
		g.datasetLast[key.dataset] = now
	}
	g.attempts++
	g.last = now
	f := &autoSyncFlight{done: make(chan struct{})}
	g.active, g.key = f, key
	g.mu.Unlock()
	e := fn()
	g.mu.Lock()
	f.err = e
	g.active = nil
	close(f.done)
	g.mu.Unlock()
	return e
}

// Only a validated empty raw snapshot is eligible. A nonempty snapshot is
// not a calendar completeness claim; do not infer gaps or stale sessions.
// Doctor, Klines and research callers never invoke this method.
func (s *v3ChartSession) fillEmptyCache(ctx context.Context, p autoSyncPolicy, g *autoSyncGate) error {
	if !p.allowed || len(s.prior.Bars) != 0 || (s.client != nil && s.client.ReadOnlyRemote()) {
		return nil
	}
	d, i := s.prior.Dataset, s.prior.Interval
	if d.Session != "regular" || (d.Period != "1m" && d.Period != "1d") {
		return nil
	}
	if p.scope == "" || p.scope != d.Scope {
		return errors.New("V3 auto-sync requires matching explicit owner scope")
	}
	now := time.Now()
	if i.End > now.UnixMilli() {
		return errors.New("V3 auto-sync cannot request future factor coverage")
	}
	want := i
	span := autoSyncMaxSpan
	if d.Period == "1d" && g.rolling {
		span = 31 * 86400000
	}
	want.Start = max(i.Start, i.End-span)
	return s.fillPinnedRange(ctx, g, want, 300)
}

// Nonempty caches require separate opt-in. The plan is based on persisted
// evidence rather than bar spacing. The server replans the same bounded
// interval at admission; recent unknown evidence is not marked complete.
func (s *v3ChartSession) refreshCachePlan(ctx context.Context, p autoSyncPolicy, g *autoSyncGate, enabled bool) error {
	if !enabled || !p.allowed || len(s.prior.Bars) == 0 || (s.client != nil && s.client.ReadOnlyRemote()) {
		return nil
	}
	d, i := s.prior.Dataset, s.prior.Interval
	if d.Session != "regular" || (d.Period != "1m" && d.Period != "1d") {
		return nil
	}
	if p.scope == "" || p.scope != d.Scope {
		return errors.New("V3 refresh requires matching explicit owner scope")
	}
	if i.End > time.Now().UnixMilli() {
		return errors.New("V3 refresh cannot request future factor coverage")
	}
	want := i
	want.Start = max(i.Start, i.End-autoSyncMaxSpan)
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	plan, e := s.client.PlanSync(ctx, d, want, 86400)
	if e != nil {
		return e
	}
	if len(plan.RefreshPending) == 0 {
		return nil
	}
	return s.fillPinnedRange(ctx, g, want, 86400)
}

func (s *v3ChartSession) fillPinnedRange(ctx context.Context, g *autoSyncGate, want v3feed.Interval, age int64) error {
	if s.client != nil && s.client.ReadOnlyRemote() {
		return v3feed.ErrInvalid
	}
	d, i := s.prior.Dataset, s.prior.Interval
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	e := g.run(ctx, autoSyncKey{d, want}, time.Now(), func() error {
		result, e := s.client.Sync(ctx, d, want, age, "interactive")
		// A validated receipt can contain committed pages even on budget
		// failure. Reload those rows without retrying or claiming coverage.
		if result.Dataset == d && result.Pages > 0 {
			return nil
		}
		return e
	})
	if e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	next, e := s.client.Load(ctx, d, i)
	if e != nil {
		return e
	}
	if e = v3feed.ValidateRollingSnapshot(s.prior, next); e != nil {
		return e
	}
	// Validate the new snapshot under the original factor bytes and pin
	// before replacing the old session cursor.
	if _, e = s.bars(ctx, next); e != nil {
		return e
	}
	s.prior = next
	return nil
}
