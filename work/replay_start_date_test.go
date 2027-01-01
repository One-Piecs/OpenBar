package main

import (
	"testing"
	"time"
)

func TestReplayDateParsing(t *testing.T) {
	a := testApp()
	for _, tc := range []struct {
		name, interval, zone, input string
		replay                      bool
		want                        time.Time
	}{
		{"daily date only", "1d", "UTC", "2026-01-01", true, time.Date(2026, 1, 1, 23, 59, 59, 999_000_000, time.UTC)},
		{"daily with time", "1d", "UTC", "2026-01-01 09:30", true, time.Date(2026, 1, 1, 23, 59, 59, 999_000_000, time.UTC)},
		{"daily across DST", "1d", "America/New_York", "2026-03-08 09:30", true, time.Date(2026, 3, 9, 3, 59, 59, 999_000_000, time.UTC)},
		{"intraday replay", "1h", "UTC", "2026-01-01 09:30", true, time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)},
		{"ordinary goto", "1d", "UTC", "2026-01-01 09:30", false, time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.interval, a.set.Chart.Zone = tc.interval, tc.zone
			a.gotoReplay = nil
			if tc.replay {
				a.gotoReplay = a.cell
			}
			at, ok := a.readGoto(tc.input)
			if !ok || at != tc.want.UnixMilli() {
				t.Fatalf("got %v, want %v", time.UnixMilli(at).UTC(), tc.want)
			}
		})
	}
}

func TestReplayDailyDateUsesSelectedCandle(t *testing.T) {
	a := testApp()
	a.interval = "1d"
	a.bars = fakeBars(30, dayMs)
	a.set.Chart.Zone = "UTC"
	for i := range a.bars {
		a.bars[i].T = time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC).UnixMilli()
	}
	tt := newTester(a, false)
	click(t, tt, "回放")
	click(t, tt, "回放起点")
	click(t, tt, "选择日期")
	a.gotoText = "2026-01-10 09:30"
	click(t, tt, "开始回放")
	if a.gotoOpen || !a.replay.active || a.replay.cut != 9 {
		t.Fatalf("January 10 selected: active %v, cut %d, date %v", a.replay.active, a.replay.cut, time.UnixMilli(a.bars[len(a.bars)-1].T).UTC())
	}
	// The date parser is also shared by the two ends of the replay loop.
	click(t, tt, "区间循环")
	a.gotoText, a.gotoEnd = "2026-01-12 08:30", "2026-01-15 16:30"
	a.submitGoto()
	r := &a.replay
	if a.gotoOpen || r.cut != 11 || firstBarAt(r.full, r.loopTo)-1 != 14 {
		t.Fatalf("loop on Jan 12–15: open %v, cut %d, end bar %d", a.gotoOpen, r.cut, firstBarAt(r.full, r.loopTo)-1)
	}
}
