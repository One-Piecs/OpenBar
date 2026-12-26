package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"candle/market"
)

type partialChartFeed struct {
	market.Feed
	bars []market.Bar
	err  error
	stop context.CancelFunc
}

func (f partialChartFeed) Klines(context.Context, string, string, int64, int) ([]market.Bar, error) {
	return slices.Clone(f.bars), f.err
}

func (f partialChartFeed) Stream(ctx context.Context, _, _ string, _ func(market.Bar, bool, int64)) error {
	f.stop()
	return ctx.Err()
}

func TestChartInitialPartialHistoryRemainsVisible(t *testing.T) {
	a := testApp()
	a.bars, a.feedPage, a.loading, a.atStart = nil, nil, true, false
	bars := fakeBars(90, 3_600_000)
	failure := errors.New("older history unavailable")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.feed(ctx, a.share, partialChartFeed{bars: bars, err: failure, stop: cancel}, a.symbol, a.interval, false)
	tt := newTester(a, true)
	defer tt.Close()
	if !slices.Equal(a.bars, bars) || a.atStart || a.loading || a.err != failure.Error() || a.feeds[a.share.key] != a.share {
		t.Fatalf("partial chart: bars=%d atStart=%v loading=%v error=%q", len(a.bars), a.atStart, a.loading, a.err)
	}
	if tt.Image() == nil {
		t.Fatal("partial history did not render")
	}
}

func TestChartOlderPartialHistoryRemainsRetryable(t *testing.T) {
	a := testApp()
	bars := fakeBars(800, 60_000)
	a.bars, a.atStart = slices.Clone(bars[200:]), false
	a.older = true
	a.olderCame(bars[:200], errors.New("older history unavailable"))
	tt := newTester(a, true)
	defer tt.Close()
	if !slices.Equal(a.bars, bars) || a.atStart || a.older || a.olderFails != 1 || time.Since(a.olderFailed) > olderPause {
		t.Fatalf("partial older page: bars=%d atStart=%v loading=%v failures=%d", len(a.bars), a.atStart, a.older, a.olderFails)
	}
	if tt.Image() == nil {
		t.Fatal("partial older page did not render")
	}
}
