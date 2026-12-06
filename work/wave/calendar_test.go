package wave

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestResolveBarCloseTimeSessionAndCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct {
		calendar, interval, open, want string
	}{
		{"XSHG", "1h", "2024-06-03T11:00:00+08:00", "2024-06-03T13:30:00+08:00"},
		{"XHKG", "1h", "2024-06-03T11:00:00+08:00", "2024-06-03T12:00:00+08:00"},
		{"XNYS", "1w", "2024-11-25T00:00:00Z", "2024-11-29T13:00:00-05:00"},
		{"XNYS", "1M", "2024-02-01T00:00:00Z", "2024-02-29T16:00:00-05:00"},
		{"24/7", "1d", "2024-02-29T00:00:00Z", "2024-03-01T00:00:00Z"},
		{"24/7", "1w", "2024-02-26T00:00:00Z", "2024-03-04T00:00:00Z"},
	} {
		t.Run(tc.calendar+"/"+tc.interval, func(t *testing.T) {
			open, err := time.Parse(time.RFC3339, tc.open)
			if err != nil {
				t.Fatal(err)
			}
			want, err := time.Parse(time.RFC3339, tc.want)
			if err != nil {
				t.Fatal(err)
			}
			got, ok := ResolveBarCloseTime(tc.calendar, tc.interval, open)
			if !ok || !got.Equal(want) {
				t.Fatalf("close = %s, ok=%t; want %s", got, ok, want)
			}
		})
	}
}

func TestResolveBarCloseTimeRejectsUnknownRegularSession(t *testing.T) {
	open, _ := time.Parse(time.RFC3339, "2024-06-03T20:00:00Z")
	if got, ok := ResolveBarCloseTime("XNYS", "1h", open); ok {
		t.Fatalf("after-hours regular bar unexpectedly resolved to %s", got)
	}
}

func TestWaveUnsupportedMarketCalendarFailsClosed(t *testing.T) {
	for _, symbol := range []string{"CME:ES1!", "CFFEX:IF2601", "FX:EURUSD", "TSE:7203", "TVC:SPX"} {
		name := CalendarForSymbol(symbol)
		if strings.HasPrefix(name, "XNYS") {
			t.Fatalf("unsupported symbol %s inherited NYSE calendar %q", symbol, name)
		}
		cal := LookupCalendar(name)
		if _, ok := cal.SessionWindowFor(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); ok {
			t.Fatalf("unsupported calendar %q reported a session", name)
		}
	}
}

func buildMarketDF(t *testing.T, start, finish string, values []float64) []RawBar {
	t.Helper()
	cal := LookupCalendar("XNYS")
	sDay, err := time.ParseInLocation("2006-01-02", start, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	eDay, err := time.ParseInLocation("2006-01-02", finish, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	var out []RawBar
	i := 0
	for d := sDay; !d.After(eDay); d = d.AddDate(0, 0, 1) {
		if _, ok := cal.SessionWindowFor(d); !ok {
			continue
		}
		p := float64(100 + (i % 9))
		if values != nil {
			if i >= len(values) {
				break
			}
			p = values[i]
		}
		out = append(out, RawBar{
			Time:   d.UnixMilli(),
			Open:   p,
			High:   p + 0.25,
			Low:    p - 0.25,
			Close:  p,
			Volume: 100,
		})
		i++
	}
	return out
}

func TestHolidayEarlyCloseAndPeriodForming(t *testing.T) {
	daily := buildMarketDF(t, "2026-09-01", "2026-11-27", nil)

	// 2026-11-27 is day after Thanksgiving -> closes at 13:00 EST (18:00 UTC).
	obs17 := time.Date(2026, 11, 27, 17, 0, 0, 0, time.UTC)
	mb17, err := NewMarketBars(daily, nil, obs17, obs17, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	d17 := mb17.Frames[Degree1D]
	w17 := mb17.Frames[Degree1W]
	if !d17[len(d17)-1].IsForming || !w17[len(w17)-1].IsForming {
		t.Fatalf("at 17:00 UTC early close day & week should still be forming: d=%v w=%v", d17[len(d17)-1].IsForming, w17[len(w17)-1].IsForming)
	}

	obs19 := time.Date(2026, 11, 27, 19, 0, 0, 0, time.UTC)
	mb19, err := NewMarketBars(daily, nil, obs19, obs19, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	d19 := mb19.Frames[Degree1D]
	w19 := mb19.Frames[Degree1W]
	m19 := mb19.Frames[Degree1M]
	q19 := mb19.Frames[Degree3M]
	if d19[len(d19)-1].IsForming || w19[len(w19)-1].IsForming {
		t.Fatalf("at 19:00 UTC early close day & week must be closed: d=%v w=%v", d19[len(d19)-1].IsForming, w19[len(w19)-1].IsForming)
	}
	if !m19[len(m19)-1].IsForming || !q19[len(q19)-1].IsForming {
		t.Fatalf("2026-11-27 month and quarter must still be forming")
	}

	nextSession := time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC)
	stale, err := NewMarketBars(daily, nil, obs17, nextSession, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	sd := stale.Frames[Degree1D]
	if !sd[len(sd)-1].IsForming {
		t.Fatal("stale observed_at before 18:00 UTC close must keep 2026-11-27 forming even when wall clock advanced")
	}
}

func TestLaterEODHistoryCannotSupplyHistoricalIntradayBar(t *testing.T) {
	daily := buildMarketDF(t, "2026-11-20", "2026-11-27", nil)
	observed := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	intraday := time.Date(2026, 11, 27, 17, 0, 0, 0, time.UTC)

	mb, err := NewMarketBars(daily, nil, observed, intraday, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	dBars := mb.Frames[Degree1D]
	if got := dBars[len(dBars)-1].Label; got != "2026-11-25" {
		t.Fatalf("historical intraday snapshot leaked unclosed 11-27 daily bar: last=%s", got)
	}
	wBars := mb.Frames[Degree1W]
	if !wBars[len(wBars)-1].IsForming {
		t.Fatal("2026-11-27 week must be forming at intraday cutoff")
	}
}

func TestDSTTransitionAndExtendedHours4HBuckets(t *testing.T) {
	// 2026-03-08 is US Spring Forward (02:00 EST -> 03:00 EDT).
	daily := buildMarketDF(t, "2026-03-02", "2026-03-10", nil)
	ny, _ := time.LoadLocation("America/New_York")
	start := time.Date(2026, 3, 9, 4, 0, 0, 0, ny) // 04:00 EDT = 08:00 UTC
	var hourly []RawBar
	for i := 0; i < 16; i++ {
		ts := start.Add(time.Duration(i) * time.Hour).UTC()
		hourly = append(hourly, RawBar{
			Time: ts.UnixMilli(), Open: 100 + float64(i), High: 101 + float64(i), Low: 99 + float64(i), Close: 100.5 + float64(i), Volume: 50,
		})
	}
	obs := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	mb, err := NewMarketBars(daily, hourly, obs, obs, MarketOpts{CalendarName: "XNYS", Extended: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(mb.Frames[Degree1H]) != 16 {
		t.Fatalf("expected 16 extended hourly bars, got %d", len(mb.Frames[Degree1H]))
	}
	if len(mb.Frames[Degree4H]) != 4 {
		t.Fatalf("expected 4 4H buckets after spring DST shift, got %d", len(mb.Frames[Degree4H]))
	}
	if mb.Frames[Degree4H][0].Label != "2026-03-09T12:00:00Z" {
		t.Fatalf("expected EDT 08:00 close = 12:00 UTC, got %s", mb.Frames[Degree4H][0].Label)
	}
}

func TestNormalizeSanitizesDuplicatesOutOfOrderAndBadOHLCV(t *testing.T) {
	t0 := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli()
	t1 := time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC).UnixMilli()
	raw := []RawBar{
		{Time: t1, Open: 101, High: 103, Low: 100, Close: 102, Volume: 10},
		{Time: t0, Open: 100, High: 102, Low: 99, Close: 101, Volume: 10},
		{Time: t1, Open: 101, High: 104, Low: 100, Close: 103, Volume: -5},        // duplicate + negative vol
		{Time: t1 + 86_400_000, Open: math.NaN(), High: 100, Low: 99, Close: 100}, // NaN dropped
		{Time: t1 + 2*86_400_000, Open: 100, High: 95, Low: 101, Close: 100},      // inverted H/L dropped
	}
	out, q := NormalizeBars(raw, false, time.UTC)
	if len(out) != 2 {
		t.Fatalf("expected 2 valid unique bars, got %d", len(out))
	}
	if out[1].Close != 103 || out[1].Volume != 0 {
		t.Fatalf("expected latest duplicate retained & volume clamped: %+v", out[1])
	}
	if q.InvalidDropped != 2 || q.DuplicateDropped != 1 || q.OutOfOrderFixed == 0 {
		t.Fatalf("unexpected quality counts: %+v", q)
	}
}

func TestCompletedLegsViolationWithMarketBars(t *testing.T) {
	dates := []string{"2026-01-05", "2026-01-06", "2026-01-07", "2026-01-08"}
	daily := buildMarketDF(t, dates[0], dates[len(dates)-1], []float64{100, 115, 95, 106})
	now := time.Date(2026, 1, 9, 3, 0, 0, 0, time.UTC)
	mb, err := NewMarketBars(daily, nil, now, now, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	points := []Pivot{
		{Time: dates[0], Price: 99.75, Kind: -1, ConfirmedAt: dates[0]},
		{Time: dates[1], Price: 115.25, Kind: 1, ConfirmedAt: dates[1]},
		{Time: dates[3], Price: 105.75, Kind: -1, ConfirmedAt: dates[3]},
	}
	cnt := ReadCount(points, 1, ImpulseLabels, 0)
	if cnt.Violation != "" {
		t.Fatalf("unexpected direct violation: %s", cnt.Violation)
	}
	code, msg := CompletedLegsViolation(mb, cnt, 0, Degree1D)
	if code != ViolationRule1 || msg == "" {
		t.Fatalf("expected Rule1 violation from MarketBars interior extreme, got code=%s msg=%s", code, msg)
	}
}
