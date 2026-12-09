//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/historysync"
	"github.com/One-Piecs/longbridge-hub/v3/native"
	"github.com/One-Piecs/longbridge-hub/v3/storage"
)

type nativeMarketFixture struct {
	nativeHistoryReader
	plan      native.SyncPlan
	result    native.HistoryResult
	syncErr   error
	syncCalls int
	quotes    []native.Quote
	events    []native.Event
}

func (f *nativeMarketFixture) HistorySyncPlan(context.Context, native.HistoryQuery, int64) (native.SyncPlan, error) {
	return f.plan, nil
}
func (f *nativeMarketFixture) SyncHistoryWithPriority(context.Context, native.HistoryQuery, time.Duration, native.SyncPriority) (native.HistoryResult, error) {
	f.syncCalls++
	return f.result, f.syncErr
}
func (f *nativeMarketFixture) PullQuotes(context.Context, []string) ([]native.Quote, error) {
	return f.quotes, nil
}
func (f *nativeMarketFixture) Subscribe(ctx context.Context, _ []string, consume func(context.Context, <-chan native.Event) error) error {
	ch := make(chan native.Event, len(f.events))
	for _, v := range f.events {
		ch <- v
	}
	close(ch)
	return consume(ctx, ch)
}
func TestNativeMarketSyncScopeAndReceipt(t *testing.T) {
	d := Dataset{Symbol: "AAPL.US", Period: "1m", Session: "regular", Adjustment: "none", Source: "longbridge", Scope: "fixture", Basis: "date-v1"}
	i := Interval{Start: 1700000040000, End: 1700000100000}
	raw := storage.Dataset(d)
	f := &nativeMarketFixture{plan: native.SyncPlan{Dataset: raw, Interval: storage.Interval(i), AsOf: time.Now().UnixMilli(), Unverified: []storage.Interval{storage.Interval(i)}, RefreshPending: []storage.Interval{storage.Interval(i)}}}
	c, err := newNativeClient(f, d.Scope, 1000)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f.plan.Dataset.Scope = "other"
	if _, err = c.Sync(ctx, d, i, 0, "interactive"); !errors.Is(err, ErrInvalid) || f.syncCalls != 0 {
		t.Fatal(err, f.syncCalls)
	}
	f.plan.Dataset = raw
	f.result = native.HistoryResult{Pages: 1, Missing: []storage.Interval{storage.Interval(i)}}
	f.syncErr = &historysync.RateLimitError{RetryAfter: 1500 * time.Millisecond}
	v, err := c.Sync(ctx, d, i, 0, "interactive")
	if !errors.Is(err, native.ErrHistoryRateLimited) || v.Error != "rate_limited" || v.RetryAfterSeconds != 2 || v.Pages != 1 || v.Complete || f.syncCalls != 1 {
		t.Fatal(v, err)
	}
	f.result = native.HistoryResult{Pages: 1, Complete: true, Missing: []storage.Interval{}}
	f.syncErr = nil
	v, err = c.Sync(ctx, d, i, 0, "prefetch")
	if err != nil || !v.Complete || f.syncCalls != 2 {
		t.Fatal(v, err)
	}
}
func TestNativeMarketQuoteIntegrity(t *testing.T) {
	at := time.Now().Add(-time.Second).UnixMilli()
	q := native.Quote{Symbol: "AAPL.US", Last: "10", EventAt: at, ReceivedAt: at, Session: "regular", Quality: "unknown", Source: "longbridge"}
	f := &nativeMarketFixture{quotes: []native.Quote{q}, events: []native.Event{{Type: "quote", Sequence: 1, Quote: q}, {Type: "quote", Sequence: 3, Quote: q}}}
	c, err := newNativeClient(f, "fixture", 1000)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	v, err := c.FetchQuotes(ctx, []string{"AAPL.US"})
	if err != nil || len(v) != 1 || v[0].Last != "10" {
		t.Fatal(v, err)
	}
	count := 0
	err = c.WatchQuotes(ctx, []string{"AAPL.US"}, func(Quote) { count++ })
	if !errors.Is(err, ErrQuoteStreamEnded) || count != 2 {
		t.Fatal(err, count)
	}
	f.events[1].Sequence = 1
	count = 0
	err = c.WatchQuotes(ctx, []string{"AAPL.US"}, func(Quote) { count++ })
	if !errors.Is(err, ErrInvalid) || count != 1 {
		t.Fatal(err, count)
	}
	f.quotes[0].Symbol = "MSFT.US"
	if _, err = c.FetchQuotes(ctx, []string{"AAPL.US"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
