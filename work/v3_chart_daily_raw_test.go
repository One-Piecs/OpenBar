package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

func TestNativeRawDailyProjection(t *testing.T) {
	now := time.Now()
	at := now.Add(-48 * time.Hour).UnixMilli()
	d := v3feed.Dataset{Symbol: "AAPL.US", Period: "1d", Session: "regular", Adjustment: "none", Source: "longbridge", Scope: "fixture", Basis: "date-v1"}
	key, _ := json.Marshal(d)
	p := v3feed.Checkpoint{Dataset: d, Interval: v3feed.Interval{Start: at - 1, End: now.UnixMilli()}, Cursor: "e1." + strings.Repeat("a", 32) + "." + v3TestDigest(key) + ".1", Bars: []v3feed.Observation{{Bar: v3feed.Bar{OpenAt: at, Open: "100", High: "105", Low: "98", Close: "103", Volume: 7}, ReceivedAt: at + 1, Revision: "1", CommitID: "1"}}}
	s := &v3ChartSession{rawDaily: true, interval: "1d", limit: 1000}
	bars, err := s.bars(context.Background(), p)
	if err != nil || len(bars) != 1 || bars[0].C != 103 || bars[0].Finality != market.FinalityUnknown || s.quoteBasis() != nil {
		t.Fatal(bars, err)
	}
	p.Bars[0].ReceivedAt = now.Add(time.Hour).UnixMilli()
	if _, err = s.bars(context.Background(), p); err == nil {
		t.Fatal("future observation admitted")
	}
}

func TestNativeChartGateRenewsBoundedWindow(t *testing.T) {
	g := &autoSyncGate{rolling: true}
	now := time.Now()
	key := autoSyncKey{interval: v3feed.Interval{Start: 1, End: 2}}
	fn := func() error { return nil }
	if err := g.run(context.Background(), key, now, fn); err != nil {
		t.Fatal(err)
	}
	if err := g.run(context.Background(), key, now.Add(30*time.Second), fn); err == nil {
		t.Fatal("duplicate admitted")
	}
	if err := g.run(context.Background(), key, now.Add(time.Minute), fn); err != nil {
		t.Fatal(err)
	}
}
