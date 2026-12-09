package main

import (
	"context"
	"testing"
	"time"

	"candle/market/v3feed"
)

type minuteRefreshFixture struct {
	v3feed.MarketDataClient
	calls int
}

func (f *minuteRefreshFixture) RefreshRegularMinute(_ context.Context, d v3feed.Dataset, version string) (bool, error) {
	f.calls++
	if d.Symbol != "AAPL.US" || version != nativeMinuteCalendarVersion {
		return false, v3feed.ErrInvalid
	}
	return true, nil
}

func TestNativeMinuteRefreshUsesChartLifetimeAndQuota(t *testing.T) {
	f := &minuteRefreshFixture{}
	s := &v3ChartSession{client: f, rawMinute: true, prior: v3feed.Checkpoint{Dataset: v3feed.Dataset{Symbol: "AAPL.US", Period: "1m", Session: "regular"}}}
	g := &autoSyncGate{rolling: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	now := time.Now()
	if err := refreshNativeMinute(ctx, s, g, now); err != nil || f.calls != 1 {
		t.Fatal(err, f.calls)
	}
	if err := refreshNativeMinute(ctx, s, g, now.Add(time.Second)); err == nil || f.calls != 1 {
		t.Fatal("duplicate refresh admitted", err, f.calls)
	}
	if err := refreshNativeMinute(ctx, s, g, now.Add(time.Minute)); err != nil || f.calls != 2 {
		t.Fatal("next minute denied", err, f.calls)
	}
	cancel()
	if err := refreshNativeMinute(ctx, s, g, now.Add(2*time.Minute)); err == nil || f.calls != 2 {
		t.Fatal("canceled chart accessed provider", err, f.calls)
	}
}

func TestNativeQuietQuoteSessionCanRenew(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if classifyQuoteSession(ctx, v3feed.ErrQuoteStreamEnded, false, true, true) != liveRenew ||
		classifyQuoteSession(ctx, v3feed.ErrLimit, false, true, true) != liveInterrupted ||
		classifyQuoteSession(ctx, v3feed.ErrInvalid, false, true, true) != liveStop ||
		classifyQuoteSession(ctx, v3feed.ErrQuoteStreamEnded, false, true, false) != liveStop {
		t.Fatal("incorrect session classification")
	}
	cancel()
	if classifyQuoteSession(ctx, v3feed.ErrQuoteStreamEnded, true, true, true) != liveStop {
		t.Fatal("canceled stream renewed")
	}
}
