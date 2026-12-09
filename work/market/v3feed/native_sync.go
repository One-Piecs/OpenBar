//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/historysync"
	"github.com/One-Piecs/longbridge-hub/v3/native"
	"github.com/One-Piecs/longbridge-hub/v3/storage"
)

type nativeSyncReader interface {
	HistorySyncPlan(context.Context, native.HistoryQuery, int64) (native.SyncPlan, error)
	SyncHistoryWithPriority(context.Context, native.HistoryQuery, time.Duration, native.SyncPriority) (native.HistoryResult, error)
}

func nativeIntervals(in []storage.Interval) []Interval {
	if in == nil {
		return nil
	}
	out := make([]Interval, len(in))
	for k, v := range in {
		out[k] = Interval{Start: v.Start, End: v.End}
	}
	return out
}
func nativeQuery(d Dataset, i Interval) native.HistoryQuery {
	return native.HistoryQuery{Symbol: d.Symbol, Period: d.Period, Session: d.Session, FromMS: i.Start, ToMS: i.End}
}
func (c *NativeClient) PlanSync(ctx context.Context, d Dataset, i Interval, age int64) (SyncPlan, error) {
	if ctx == nil || !c.accepts(d) || !validSyncPlanRequest(d, i, age) {
		return SyncPlan{}, ErrInvalid
	}
	r, ok := c.reader.(nativeSyncReader)
	if !ok {
		return SyncPlan{}, ErrInvalid
	}
	p, err := r.HistorySyncPlan(ctx, nativeQuery(d, i), age)
	if err != nil {
		return SyncPlan{}, nativeReadError(err)
	}
	v := SyncPlan{Dataset: nativeDataset(p.Dataset), Interval: Interval{Start: p.Interval.Start, End: p.Interval.End}, AsOf: p.AsOf, MaxAgeSeconds: p.MaxAgeSeconds, Unverified: nativeIntervals(p.Unverified), RefreshPending: nativeIntervals(p.RefreshPending), Complete: p.Complete}
	return validateSyncPlan(ctx, d, i, age, v)
}

// Sync validates the actual immutable Engine dataset through a cache-only
// plan before any provider admission. A mismatched configured scope cannot
// mutate another owner's history. Preserve partial commit receipts on error.
func (c *NativeClient) Sync(ctx context.Context, d Dataset, i Interval, age int64, priority string) (SyncResult, error) {
	if ctx == nil || !c.accepts(d) || !validSyncRequest(d, i, age, priority) {
		return SyncResult{}, ErrInvalid
	}
	r, ok := c.reader.(nativeSyncReader)
	if !ok {
		return SyncResult{}, ErrInvalid
	}
	if _, err := c.PlanSync(ctx, d, i, age); err != nil {
		return SyncResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	p, err := r.SyncHistoryWithPriority(ctx, nativeQuery(d, i), time.Duration(age)*time.Second, native.SyncPriority(priority))
	v := SyncResult{Dataset: d, Pages: p.Pages, Missing: nativeIntervals(p.Missing), Complete: p.Complete && err == nil, RefreshPending: nativeIntervals(p.RefreshPending), Joined: p.Joined}
	var rate *historysync.RateLimitError
	switch {
	case err == nil:
	case errors.Is(err, native.ErrHistoryPageBudget):
		v.Error = "page_budget_exhausted"
	case errors.As(err, &rate):
		v.Error = "rate_limited"
		n := rate.RetryAfter / time.Second
		if rate.RetryAfter%time.Second != 0 {
			n++
		}
		v.RetryAfterSeconds = int64(max(n, 1))
		if v.RetryAfterSeconds > 86400 {
			return SyncResult{}, ErrInvalid
		}
	case errors.Is(err, native.ErrHistorySymbolBudget):
		v.Error = "symbol_budget_exhausted"
	case errors.Is(err, native.ErrHistoryBusy):
		v.Error = "busy"
	case errors.Is(err, native.ErrInvalid):
		v.Error = "invalid_request"
	case errors.Is(err, native.ErrUnsupported):
		v.Error = "unsupported"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		v.Error = "sync_cancelled"
	default:
		v.Error = "sync_failed"
	}
	if !validSyncReceipt(v, d, i) {
		return SyncResult{}, ErrInvalid
	}
	if err != nil {
		return v, nativeReadError(err)
	}
	return v, ctx.Err()
}

// RefreshRegularMinute is an optional Native desktop capability. The Hub
// chooses the elapsed session interval, owner scope and guarded priority.
func (c *NativeClient) RefreshRegularMinute(ctx context.Context, d Dataset, version string) (bool, error) {
	if ctx == nil || !c.accepts(d) || d.Source != "longbridge" || d.Period != "1m" || d.Session != "regular" || d.Adjustment != "none" {
		return false, ErrInvalid
	}
	r, ok := c.reader.(interface {
		RefreshMinute(context.Context, string, string) (native.MinuteRefreshResult, error)
	})
	if !ok {
		return false, ErrInvalid
	}
	out, err := r.RefreshMinute(ctx, d.Symbol, version)
	return out.Attempted, nativeReadError(err)
}
