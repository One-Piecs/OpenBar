package main

import (
	"testing"
	"time"

	"candle/market"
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
