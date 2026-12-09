package main

import (
	"context"
	"sort"
	"sync"
	"time"

	"candle/market"
)

// Each shared chart series owns one recovery loop, not one per visible cell.
// Keep a bounded per-bar revision table so a REST response cannot overwrite a
// stream update received while the request was in flight.
type marketBarWatermark struct {
	mu sync.Mutex
	rev uint64
	floor uint64
	byTime map[int64]uint64
}

func (w *marketBarWatermark) mark(t int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rev++
	if w.byTime == nil {
		w.byTime = make(map[int64]uint64)
	}
	w.byTime[t] = w.rev
	if len(w.byTime) > 2048 {
		// Dropping a revision must fail closed for an in-flight recovery.
		clear(w.byTime)
		w.byTime[t] = w.rev
		w.floor = w.rev
	}
}

func (w *marketBarWatermark) version() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.rev
}

func (w *marketBarWatermark) safe(got []market.Bar, since uint64) []market.Bar {
	w.mu.Lock()
	defer w.mu.Unlock()
	if since < w.floor {
		return nil
	}
	out := make([]market.Bar, 0, len(got))
	for _, b := range got {
		if w.byTime[b.T] <= since {
			out = append(out, b)
		}
	}
	return out
}

// A periodic pull catches a missing final push even while the WS stays open.
// Recovery on focus/restore checks the full recent page. Hub owns rate limits.
func (a *application) reconcileMarketBars(ctx context.Context, f *sharedFeed, lb market.Longbridge, sym, iv string, watermark *marketBarWatermark) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		count := 200
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-f.recoverMarket:
			count = 1000
		case <-f.previewRecovery:
			count = 5
		}
		rev := watermark.version()
		query, cancel := context.WithTimeout(ctx, 20*time.Second)
		got, err := lb.FreshKlines(query, sym, iv, count)
		cancel()
		if err != nil || len(got) == 0 || ctx.Err() != nil {
			continue
		}
		a.post(func() {
			if ctx.Err() != nil || a.feeds[f.key] != f {
				return
			}
			rows := watermark.safe(got, rev)
			if len(rows) == 0 {
				return
			}
			var recovered []market.Bar
			a.each(f, func() {
				before := a.live()
				// Never bridge a disjoint page with fabricated continuity.
				// The existing reconnect path handles ranges exceeding a page.
				if len(before) == 0 || rows[0].T > before[len(before)-1].T {
					if count < 1000 {
						select { case f.recoverMarket <- struct{}{}: default: }
					}
					return
				}
				if !marketRecoveryChanges(before, rows) {
					return
				}
				if a.cell == a.activeCell() {
					at := a.autoState()
					at.Queue, at.resync, at.SignalT = nil, true, 0
				}
				a.addBars(rows)
				recovered = a.live()
			})
			if len(recovered) > 0 {
				a.seedIndicatorAlerts(sym, iv, recovered)
			}
		})
	}
}

func marketRecoveryChanges(before, got []market.Bar) bool {
	for _, b := range got {
		i := sort.Search(len(before), func(i int) bool { return before[i].T >= b.T })
		if i == len(before) || before[i] != b {
			return true
		}
	}
	return false
}
