package main

import (
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

func TestWaveCalendarAwareRawCloseTimes(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, interval, start, want string
	}{
		{"regular close", "1h", "2024-11-27T15:30:00-05:00", "2024-11-27T16:00:00-05:00"},
		{"early close", "30m", "2024-11-29T12:30:00-05:00", "2024-11-29T13:00:00-05:00"},
		{"dst spring", "1d", "2024-03-11T09:30:00-04:00", "2024-03-11T16:00:00-04:00"},
		{"dst autumn", "1d", "2024-11-04T09:30:00-05:00", "2024-11-04T16:00:00-05:00"},
		{"daily midnight stamp", "1d", "2024-11-04T00:00:00Z", "2024-11-04T16:00:00-05:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, _ := time.Parse(time.RFC3339, tc.start)
			want, _ := time.Parse(time.RFC3339, tc.want)
			got := marketBarsToWaveRawFor([]market.Bar{{T: start.UnixMilli()}}, mustIntervalMs(t, tc.interval), "test", "XNYS", tc.interval)
			if len(got) != 1 || got[0].CloseTime != want.UnixMilli() {
				t.Fatalf("close time = %s, want %s", time.UnixMilli(got[0].CloseTime).In(loc), want.In(loc))
			}
		})
	}
}

func TestWaveLocalFallbackPreservesWeeklyAndMonthlyInputGranularity(t *testing.T) {
	if !waveIntervalIsDaily("1d") {
		t.Fatal("daily interval should use the daily multi-timeframe adapter")
	}
	for _, interval := range []string{"1w", "1M", "3M"} {
		if waveIntervalIsDaily(interval) {
			t.Errorf("%s bars must not be reinterpreted as daily bars", interval)
		}
	}
}

func mustIntervalMs(t *testing.T, key string) int64 {
	t.Helper()
	iv, ok := intervalOf(key)
	if !ok {
		t.Fatalf("unknown interval %q", key)
	}
	return iv.ms
}

func TestWaveSplitClosedBarsReplaySubStepLen1(t *testing.T) {
	a := testApp()
	a.replay.active = true
	base := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC).UnixMilli()
	bar := market.Bar{T: base, O: 100, H: 101, L: 99, C: 100.5, V: 10}
	a.bars = []market.Bar{bar}
	a.replay.full = []market.Bar{bar, {T: base + 3_600_000, O: 100.5, H: 102, L: 100, C: 101, V: 10}}
	a.replay.step = "1m"
	a.replay.sub = []market.Bar{
		{T: base, O: 100, H: 100.5, L: 99.8, C: 100.2, V: 5},
		{T: base + 60_000, O: 100.2, H: 101, L: 99, C: 100.5, V: 5},
	}
	a.replay.subCut = 0
	if got := a.splitWaveClosedBars(); len(got) != 0 {
		t.Fatalf("mid-bucket 1m substep with 1 bar leaked unclosed candle: len=%d", len(got))
	}
	a.replay.subCut = 1
	if got := a.splitWaveClosedBars(); len(got) != 1 {
		t.Fatalf("completed 1m substep should yield 1 closed bar: len=%d", len(got))
	}
}

func TestWaveLocalFallbackProvenanceAndNonGhostBars(t *testing.T) {
	bars := fakeBars(60, 3_600_000)
	asOf := time.UnixMilli(bars[len(bars)-1].T).Add(time.Hour)
	obs := asOf
	res, ok := waveLocalFallback(bars, "BTCUSDT", "1h", "", "", wave.DefaultConfig(), obs, asOf)
	if !ok {
		t.Fatal("expected local fallback to succeed")
	}
	if res.DataProvenance != "live_observed" {
		t.Fatalf("live DataProvenance = %q, want live_observed", res.DataProvenance)
	}
	row := res.Levels[wave.Degree1H]
	if row == nil || len(row.Bars) == 0 {
		t.Fatal("expected non-empty 1H bars in fallback result")
	}
	for i, b := range row.Bars {
		if b.Close <= 0 {
			t.Fatalf("ghost zero bar found at %d: %+v", i, b)
		}
	}

	replayRes, ok := waveLocalFallback(bars, "BTCUSDT", "1h", "", "", wave.DefaultConfig(), obs.Add(24*time.Hour), asOf)
	if !ok || replayRes.DataProvenance != "replay_reconstructed" {
		t.Fatalf("replay DataProvenance = %q (ok=%t), want replay_reconstructed", replayRes.DataProvenance, ok)
	}
}
