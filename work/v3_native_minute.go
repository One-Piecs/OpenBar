package main

import (
	"context"
	"time"

	"candle/market/v3feed"
)

// Pin the existing diagnostic calendar explicitly. Unknown days never
// trigger provider refresh; future calendar coverage must be maintained.
const nativeMinuteCalendarVersion = "longbridge-openapi-go-v0.31.0@2026-12-08"

type nativeMinuteRefresher interface {
	RefreshRegularMinute(context.Context, v3feed.Dataset, string) (bool, error)
}

// The shared desktop admission lane prevents concurrent mutation across
// tabs. The Engine independently enforces persistent provider budgets.
// The minute bucket is an admission key, not a provider request interval.
func refreshNativeMinute(ctx context.Context, s *v3ChartSession, gate *autoSyncGate, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d := s.prior.Dataset
	r, ok := s.client.(nativeMinuteRefresher)
	if !ok || !s.rawMinute || d.Period != "1m" || d.Session != "regular" {
		return v3feed.ErrInvalid
	}
	end := now.Truncate(time.Minute).UnixMilli()
	key := autoSyncKey{dataset: d, interval: v3feed.Interval{Start: end - 60000, End: end}}
	return gate.run(ctx, key, now, func() error {
		_, err := r.RefreshRegularMinute(ctx, d, nativeMinuteCalendarVersion)
		return err
	})
}
