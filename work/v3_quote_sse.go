package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"time"

	"candle/market/v3feed"
)

func v3QuoteSSEEnabled() bool { return os.Getenv("OPENBAR_V3_ALLOW_QUOTE_SSE") == "1" }

var v3SSEBudget liveSessionBudget

type quoteDisplayBatch struct {
	quotes   map[string]v3feed.Quote
	previews map[string]v3feed.QuoteMinutePreview
}

func (b *quoteDisplayBatch) observe(q v3feed.Quote, now time.Time) {
	if b.quotes == nil {
		b.quotes = map[string]v3feed.Quote{}
		b.previews = map[string]v3feed.QuoteMinutePreview{}
	}
	b.quotes[q.Symbol] = q
	p := b.previews[q.Symbol]
	p.Observe(q, now)
	b.previews[q.Symbol] = p
}
func (b quoteDisplayBatch) snapshot() quoteDisplayBatch {
	return quoteDisplayBatch{maps.Clone(b.quotes), maps.Clone(b.previews)}
}
func (a *application) adoptQuoteBatch(ctx context.Context, key quoteWatchKey, names map[string]string, b quoteDisplayBatch) {
	if ctx.Err() != nil || a.v3QuoteWatch.key != key || a.set.HubV2 || a.set.HubOff {
		return
	}
	a.v3DisplayQuotes = map[string]v3feed.Quote{}
	a.v3QuotePreviews = map[string]v3feed.QuoteMinutePreview{}
	a.v3QuotePreview = v3feed.QuoteMinutePreview{}
	for s, q := range b.quotes {
		if sym, ok := names[s]; ok {
			a.v3DisplayQuotes[sym] = q
		}
	}
	for s, p := range b.previews {
		if _, ok := names[s]; ok {
			a.v3QuotePreviews[s] = p
		}
	}
}

// One watch owner, one mailbox with immutable per-symbol snapshots.
// Multi-symbol expansion requires separate explicit authorization.
func (a *application) startV3QuoteSSE(ctx context.Context, key quoteWatchKey, ss []string) {
	names := map[string]string{}
	var symbols []string
	for _, sym := range ss {
		s, e := v3ChartSymbol(sym)
		if key.owner != nil {
			s, e = nativeDesktopSymbol(sym)
		}
		if e != nil {
			return
		}
		names[s] = sym
		symbols = append(symbols, s)
	}
	if len(symbols) == 0 || len(symbols) > v3feed.MaxQuoteStreamSymbols || len(names) != len(symbols) {
		return
	}
	a.spawn(func() {
		c, e := (v3ChartFeed{owner: key.owner, base: key.base, token: key.token, lanCA: key.lanCA, lanToken: key.lanToken}).marketClient(1)
		if e != nil {
			return
		}
		defer c.Close()
		_ = runQuoteDisplaySampler(ctx, 250*time.Millisecond, a.post, func(b quoteDisplayBatch) {
			a.adoptQuoteBatch(ctx, key, names, b)
		}, func(offer func(quoteDisplayBatch)) error {
			watch := func() liveSessionEnd {
				var batch quoteDisplayBatch
				heard := false
				observe := func(q v3feed.Quote) {
					now := time.Now()
					heard = heard || v3QuoteVisible(q, now)
					batch.observe(q, now)
					offer(batch.snapshot())
				}
				var e error
				if h, ok := c.(*v3feed.Client); ok {
					if key.multi {
						e = h.WatchQuotesSSE(ctx, symbols, observe)
					} else {
						e = h.WatchQuoteSSE(ctx, symbols[0], observe)
					}
				} else {
					e = c.WatchQuotes(ctx, symbols, observe)
				}
				offer(quoteDisplayBatch{})
				return classifyQuoteSession(ctx, e, heard, key.renew, key.owner != nil)
			}
			if key.owner != nil {
				runNativeQuoteSessions(ctx, watch)
			} else {
				policy := quoteSessionPolicy(key.renew)
				policy.units = len(symbols)
				runLiveSessionsClassified(ctx, &v3SSEBudget, policy, watch)
			}
			return nil
		})
	})
}

func classifyQuoteSession(ctx context.Context, err error, heard, renew, native bool) liveSessionEnd {
	if ctx.Err() != nil {
		return liveStop
	}
	if !heard && !native {
		return liveStop
	}
	if errors.Is(err, v3feed.ErrQuoteStreamEnded) || errors.Is(err, context.DeadlineExceeded) {
		return liveRenew
	}
	if renew && (errors.Is(err, v3feed.ErrQuoteStreamInterrupted) || (native && errors.Is(err, v3feed.ErrLimit))) {
		return liveInterrupted
	}
	return liveStop
}


// Native Engine owns rolling per-symbol and concurrent-stream quotas.
// A healthy lease may renew indefinitely; interruption backoff is bounded.
func runNativeQuoteSessions(ctx context.Context, watch func() liveSessionEnd) {
	runNativeQuoteSessionsWithWait(ctx, watch, waitLiveSession)
}

func runNativeQuoteSessionsWithWait(ctx context.Context, watch func() liveSessionEnd, wait func(context.Context, time.Duration) bool) {
	consecutive := 0
	for ctx.Err() == nil {
		end := watch()
		if end == liveStop {
			return
		}
		if end == liveInterrupted {
			consecutive++
		} else {
			consecutive = 0
		}
		delay := 2 * time.Second
		if consecutive > 0 {
			delay = min(delay*time.Duration(1<<min(consecutive-1, 5)), time.Minute)
		}
		if !wait(ctx, delay) {
			return
		}
	}
}
