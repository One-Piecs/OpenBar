package pine

import (
	"math"
	"testing"
	"time"

	"candle/market"
)

// The calendar functions read a time in the zone they are given, as an IANA
// name or an offset, and time() its session in it: 14:30 UTC on 2 November
// 2026 is 09:30 in New York, and 23:30 of the same day in Tokyo.
func TestTimezoneArguments(t *testing.T) {
	at := time.Date(2026, 11, 2, 14, 30, 0, 0, time.UTC).UnixMilli()
	na := math.NaN()
	for _, c := range []struct {
		expr string
		want float64
	}{
		{`hour(time)`, 14},
		{`hour(time, "America/New_York")`, 9},
		{`hour(time, "UTC-5")`, 9},
		{`minute(time, "GMT+0530")`, 0},
		{`dayofmonth(time + 3600000, "Asia/Tokyo")`, 3},
		{`dayofweek(time + 3600000, "Asia/Tokyo")`, 3},
		{`time("30", "0930-1600", "America/New_York")`, float64(at)},
		{`time("30", "0930-1600", "UTC-5")`, float64(at)},
		{`time("30", "0930-1600", "UTC+9")`, na},
		{`time("30", "0000-0000")`, float64(at)},
		{`time("30", "1700-1700")`, float64(at)},
		{`time("30", "0000-0000:2")`, float64(at)}, // a Monday
		{`time("30", "0000-0000:17")`, na},
		// An explicit zone also sets the Fork's daily bucket boundary.
		{`time("D", "", "America/New_York")`, float64(at - 9*3_600_000 - 30*60_000)},
	} {
		m := runEnv(t, "//@version=6\nindicator(\"x\")\nplot("+c.expr+")", []market.Bar{{T: at, O: 1, H: 1, L: 1, C: 1}},
			Env{IntervalMs: 1_800_000, Period: "30", Loc: time.UTC, DayOf: func(t int64) int64 { return t / 86_400_000 * 86_400_000 }})
		if got := m.Plots[0][0]; got != c.want && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("%s = %v, want %v", c.expr, got, c.want)
		}
	}
}

// A month closes when the next one opens on the exchange's clock, whatever its
// days: time_close on a chart of months, and time_close("M") on any other.
func TestMonthlyTimeClose(t *testing.T) {
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	const day = 86_400_000
	utc := time.UTC
	for _, c := range []struct {
		expr   string
		at     time.Time
		period string
		ms     int64
		want   time.Time
	}{
		{`time_close`, time.Date(2026, 1, 1, 0, 0, 0, 0, utc), "M", 30 * day, time.Date(2026, 2, 1, 0, 0, 0, 0, utc)},
		{`time_close`, time.Date(2026, 2, 1, 0, 0, 0, 0, utc), "M", 30 * day, time.Date(2026, 3, 1, 0, 0, 0, 0, utc)},
		{`time_close("")`, time.Date(2026, 2, 1, 0, 0, 0, 0, utc), "M", 30 * day, time.Date(2026, 3, 1, 0, 0, 0, 0, utc)},
		{`time_close("M")`, time.Date(2026, 1, 31, 12, 0, 0, 0, utc), "60", 3_600_000, time.Date(2026, 2, 1, 0, 0, 0, 0, utc)},
		{`time_close("M")`, time.Date(2028, 2, 10, 0, 0, 0, 0, utc), "D", day, time.Date(2028, 3, 1, 0, 0, 0, 0, utc)},
		{`time_close("3M")`, time.Date(2026, 5, 10, 0, 0, 0, 0, utc), "D", day, time.Date(2026, 7, 1, 0, 0, 0, 0, utc)},
		{`time_close("12M")`, time.Date(2026, 5, 10, 0, 0, 0, 0, utc), "D", day, time.Date(2027, 1, 1, 0, 0, 0, 0, utc)},
		// The chart calls a bar of three months "M" too.
		{`time_close`, time.Date(2026, 1, 1, 0, 0, 0, 0, utc), "M", 90 * day, time.Date(2026, 4, 1, 0, 0, 0, 0, utc)},
		// And one of 45 days, which is no number of months.
		{`time_close`, time.Date(2026, 1, 1, 0, 0, 0, 0, utc), "M", 45 * day, time.Date(2026, 2, 15, 0, 0, 0, 0, utc)},
		// Over the change of clocks, and a future's month, open the evening before.
		{`time_close("M")`, time.Date(2026, 3, 10, 0, 0, 0, 0, chicago), "D", day, time.Date(2026, 4, 1, 0, 0, 0, 0, chicago)},
		{`time_close`, time.Date(2026, 1, 31, 17, 0, 0, 0, chicago), "M", 30 * day, time.Date(2026, 2, 28, 17, 0, 0, 0, chicago)},
		{`time_close`, time.Date(2026, 3, 31, 17, 0, 0, 0, chicago), "M", 30 * day, time.Date(2026, 4, 30, 17, 0, 0, 0, chicago)},
		// Every other bar is as long as its size.
		{`time_close`, time.Date(2026, 1, 5, 0, 0, 0, 0, utc), "W", 7 * day, time.Date(2026, 1, 12, 0, 0, 0, 0, utc)},
		{`time_close("D")`, time.Date(2026, 1, 5, 7, 0, 0, 0, utc), "60", 3_600_000, time.Date(2026, 1, 6, 0, 0, 0, 0, utc)},
	} {
		m := runEnv(t, "//@version=6\nindicator(\"x\")\nplot("+c.expr+")", []market.Bar{{T: c.at.UnixMilli(), O: 1, H: 1, L: 1, C: 1}},
			Env{IntervalMs: c.ms, Period: c.period, Loc: c.at.Location()})
		if got := time.UnixMilli(int64(m.Plots[0][0])).In(c.at.Location()); !got.Equal(c.want) {
			t.Errorf("%s of %s at %v = %v, want %v", c.expr, c.period, c.at, got, c.want)
		}
	}
}
