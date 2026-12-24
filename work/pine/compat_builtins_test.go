package pine

import (
	"math"
	"testing"
	"time"
)

// The string functions and time's bars_back are TradingView's.
func TestCompatStringFunctions(t *testing.T) {
	s, m := run(t, `//@version=6
indicator("t")
a = input.string("", "a")
plot(str.startswith("AB=CD zone", "AB=") ? 1 : 0)
plot(str.startswith("AB=CD zone", "BC") ? 1 : 0)
plot(str.endswith("Band failed", "failed") ? 1 : 0)
plot(str.endswith("Band failed", "live") ? 1 : 0)
plot(str.replace_all("AB=CD + BC 1.272 + BC 2.0", " + ", " / ") == "AB=CD / BC 1.272 / BC 2.0" ? 1 : 0)
plot(str.substring("B\nnote", 1) == "\nnote" ? 1 : 0)
plot(str.substring("abcdef", 1, 3) == "bc" ? 1 : 0)
plot(str.substring("abcdef", -2) == "ef" ? 1 : 0)
plot(str.repeat("0", 3) == "000" ? 1 : 0)
plot(str.length(str.repeat("ab", 0)))
plot(str.length(str.contains(a, "x") ? "" : str.repeat("ab", 1000001)) <= 2000002 ? 1 : 0)
`, testBars(5))
	for i, want := range []float64{1, 0, 1, 0, 1, 1, 1, 1, 1, 0, 1} {
		if got := m.Plots[i][4]; got != want {
			t.Fatalf("plot %d: %g, want %g", i, got, want)
		}
	}
	_ = s
}

// time(timeframe, bars_back) and time_close(timeframe, bars_back) read the
// bar bars_back bars away on the chart, na where no such bar is loaded.
func TestCompatTimeBarsBack(t *testing.T) {
	bars := testBars(300) // hourly from Thursday 1970-01-01 00:00 UTC
	src := `//@version=6
indicator("t")
plot(time("W"))
plot(time("W", bars_back = -1))
plot(time("W", -1) - time("W"))
plot(time_close("D", bars_back = -1))
plot(time("D", bars_back = 2))
plot(time("", bars_back = -3))
plot(time("W", bars_back = 1))
`
	_, m := run(t, src, bars)
	monday := float64(time.Date(1970, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli())
	if got := m.Plots[0][95]; got != monday-7*86_400_000 {
		t.Fatalf("Sunday's week: %v, want the week before Monday 5 January 1970", time.UnixMilli(int64(got)).UTC())
	}
	if got := m.Plots[0][96]; got != monday {
		t.Fatalf("Monday's week: %v", time.UnixMilli(int64(got)).UTC())
	}
	if m.Plots[2][95] != 7*86_400_000 || m.Plots[2][96] != 0 {
		t.Fatalf("the bar before Monday should see the next bar in another week: %g %g", m.Plots[2][95], m.Plots[2][96])
	}
	if got := m.Plots[3][95]; got != monday+86_400_000 {
		t.Fatalf("time_close of Sunday's day: %v", time.UnixMilli(int64(got)).UTC())
	}
	for _, last := range []int{299} {
		for _, j := range []int{1, 3, 5} {
			if !math.IsNaN(m.Plots[j][last]) {
				t.Fatalf("plot %d on the last bar: %g, want na: the next bar is not loaded", j, m.Plots[j][last])
			}
		}
	}
	if got := m.Plots[4][10]; got != float64(bars[8].T/86_400_000*86_400_000) {
		t.Fatalf("time(\"D\", 2) at bar 10: %v, want the open of bar 8's day", time.UnixMilli(int64(got)).UTC())
	}
	if got := m.Plots[5][10]; got != float64(bars[13].T) {
		t.Fatalf("time(\"\", -3) at bar 10: %v, want bar 13's open", time.UnixMilli(int64(got)).UTC())
	}
	if got := m.Plots[6][96]; got != monday-7*86_400_000 {
		t.Fatalf("time(\"W\", 1) on Monday: %v, want the Sunday's week", time.UnixMilli(int64(got)).UTC())
	}
}

// A zone written UTC+8 or GMT-5, as on TradingView, is that zone, not the
// chart's clock that time.LoadLocation's failure used to fall back to.
func TestCompatTimeOffsetZone(t *testing.T) {
	bars := testBars(48) // hourly from 00:00 UTC
	src := `//@version=6
indicator("t")
in8 = time(timeframe.period, "0900-1000", "UTC+8")
in0 = time(timeframe.period, "0900-1000", "UTC+0")
in5h = time(timeframe.period, "0530-0630", "UTC+5:30")
plot(not na(in8) ? 1 : 0)
plot(not na(in0) ? 1 : 0)
plot(not na(in5h) ? 1 : 0)
plot(hour(time, "UTC+8"))
plot(not na(time("D", "0000-0000", "GMT+8")) ? time("D", "0000-0000", "GMT+8") : na)
`
	_, m := run(t, src, bars)
	for i := range bars {
		utcHour := i % 24
		want8, want0, want5h := 0.0, 0.0, 0.0
		// UTC+8: the 09:00-10:00 session covers the bar at 01:00 UTC.
		if utcHour == 1 {
			want8 = 1
		}
		// UTC+0: the 09:00-10:00 session covers the bar at 09:00 UTC.
		if utcHour == 9 {
			want0 = 1
		}
		// UTC+5:30: every whole UTC hour is :30 there; 05:30 is inside
		// 0530-0630, 06:30 is its excluded end, so only 00:00 UTC qualifies.
		if utcHour == 0 {
			want5h = 1
		}
		if m.Plots[0][i] != want8 || m.Plots[1][i] != want0 || m.Plots[2][i] != want5h {
			t.Fatalf("bar %d: sessions %g %g %g, want %g %g %g", i, m.Plots[0][i], m.Plots[1][i], m.Plots[2][i], want8, want0, want5h)
		}
		if m.Plots[3][i] != float64((utcHour+8)%24) {
			t.Fatalf("bar %d: hour at UTC+8 is %g", i, m.Plots[3][i])
		}
	}
	// A day keyed at GMT+8 changes at 16:00 UTC, where the clock there turns midnight.
	if m.Plots[4][15] == m.Plots[4][16] {
		t.Fatal("the GMT+8 day did not turn at 16:00 UTC")
	}
}

// time's three parameters read as before where no offset zone is named.
func TestCompatTimeOwnZoneStillLoads(t *testing.T) {
	bars := testBars(48)
	_, m := run(t, `//@version=6
indicator("t")
inNy = time(timeframe.period, "0930-1600", "America/New_York")
plot(not na(inNy) ? 1 : 0)
plot(not na(time("D", "0000-0000", "America/New_York")) ? 1 : 0)
plot(not na(time(timeframe.period, "0930-1600")) ? 1 : 0)
`, bars)
	// January 1970 is before New York's daylight time, so it is UTC-5. Bars
	// land on whole UTC hours, i.e. minute 00 local: 09:00 is before the
	// 09:30 open, so only 10:00 through 15:00 are inside 0930-1600.
	for i := range bars {
		hour := (i%24 - 5 + 24) % 24
		want := 0.0
		if hour >= 10 && hour < 16 {
			want = 1
		}
		if m.Plots[0][i] != want {
			t.Fatalf("bar %d: in New York's session %g, want %g", i, m.Plots[0][i], want)
		}
	}
}

// chart.is_standard says whether the chart's bars are traded prices.
func TestCompatChartIsStandard(t *testing.T) {
	src := `//@version=6
indicator("t")
plot(chart.is_standard ? 1 : 0)`
	_, plain := run(t, src, testBars(3))
	if plain.Plots[0][2] != 1 {
		t.Fatal("a default Env has standard bars")
	}
	for _, c := range []struct {
		transformed bool
		want        float64
	}{{false, 1}, {true, 0}} {
		s, err := Compile(src)
		if err != nil {
			t.Fatal(err)
		}
		m := s.Run(nil, testBars(3), nil, 0, Env{IntervalMs: 3_600_000, Period: "60", ChartTransformed: c.transformed})
		if m.Plots[0][2] != c.want {
			t.Fatalf("ChartTransformed %t: chart.is_standard %g", c.transformed, m.Plots[0][2])
		}
	}
}
