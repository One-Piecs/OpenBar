package wave

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestResolveBarCloseTimeSessionAndCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct {
		calendar, interval, open, want string
	}{
		{"XSHG", "1h", "2024-06-03T11:00:00+08:00", "2024-06-03T11:30:00+08:00"},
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

func mustDateInCal(t *testing.T, dateStr string, cal CalendarSpec) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", dateStr, cal.Loc)
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, cal.Loc)
}

func TestLookupCalendarAliasesAndMetadata(t *testing.T) {
	if CalendarVersion != "openbar-calendar-v4-authoritative" {
		t.Fatalf("unexpected CalendarVersion: %q", CalendarVersion)
	}
	for alias, want := range map[string]string{
		"SSE":    "XSHG",
		"XSHG":   "XSHG",
		"SZSE":   "XSHE",
		"XSHE":   "XSHE",
		"HKEX":   "XHKG",
		"XHKG":   "XHKG",
		"NYSE":   "XNYS",
		"NASDAQ": "XNYS",
		"AMEX":   "XNYS",
		"XNAS":   "XNYS",
		"XNYS":   "XNYS",
	} {
		cal := LookupCalendar(alias)
		if cal.Name != want {
			t.Fatalf("LookupCalendar(%q).Name = %q, want %q", alias, cal.Name, want)
		}
		if cal.CoverageStart == "" || cal.CoverageEnd == "" || cal.Source == "" || cal.UpdatedAt == "" {
			t.Fatalf("LookupCalendar(%q) missing metadata: %+v", alias, cal)
		}
	}
}

func TestWaveNYSEHolidayCalendar(t *testing.T) {
	cal := LookupCalendar("XNYS")
	holidays := []string{
		"2024-01-01", "2024-01-15", "2024-02-19", "2024-03-29", "2024-05-27",
		"2024-06-19", "2024-07-04", "2024-09-02", "2024-11-28", "2024-12-25",
		"2025-01-01", "2025-01-09", "2025-04-18", "2025-07-04",
		"2026-01-01", "2026-07-03", "2026-12-25",
	}
	for _, day := range holidays {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionClosedHoliday {
			t.Fatalf("%s status = %s, want %s", day, st, SessionClosedHoliday)
		}
		if _, ok := ResolveBarCloseTime("XNYS", "1d", d); ok {
			t.Fatalf("expected closed day %s to reject 1d bar resolution", day)
		}
	}
}

func TestWaveNYSEEarlyClose(t *testing.T) {
	cal := LookupCalendar("XNYS")
	earlyDays := []string{"2024-07-03", "2024-11-29", "2024-12-24", "2025-07-03", "2025-11-28", "2025-12-24", "2026-11-27", "2026-12-24"}
	for _, day := range earlyDays {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionHalfDay {
			t.Fatalf("%s status = %s, want %s", day, st, SessionHalfDay)
		}
		w, ok := cal.SessionWindowFor(d)
		if !ok || w.Close.In(cal.Loc).Hour() != 13 {
			t.Fatalf("%s SessionWindowFor close = %v (ok=%t), want 13:00 ET", day, w.Close.In(cal.Loc), ok)
		}
		bar1230 := time.Date(d.Year(), d.Month(), d.Day(), 12, 30, 0, 0, cal.Loc)
		got, st, ok := ResolveBarCloseTimeForSession("XNYS", "rth", "1h", bar1230)
		if !ok || st != SessionHalfDay || got.In(cal.Loc).Hour() != 13 || got.In(cal.Loc).Minute() != 0 {
			t.Fatalf("%s 12:30 1h close = %v (st=%s ok=%t), want 13:00 ET", day, got.In(cal.Loc), st, ok)
		}
	}
}

func TestWaveChinaSpringFestival(t *testing.T) {
	cal := LookupCalendar("SSE")
	closed := []string{
		"2024-02-09", "2024-02-12", "2024-02-13", "2024-02-14", "2024-02-15", "2024-02-16",
		"2025-01-28", "2025-02-04",
		"2026-02-16", "2026-02-23",
	}
	for _, day := range closed {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionClosedHoliday {
			t.Fatalf("%s status = %s, want %s", day, st, SessionClosedHoliday)
		}
	}
	// Mainland makeup weekend workdays remain closed for A-share trading.
	for _, wknd := range []string{"2024-02-04", "2024-02-18"} {
		d := mustDateInCal(t, wknd, cal)
		if st := cal.SessionStatus(d); st != SessionClosedWeekend {
			t.Fatalf("makeup weekend %s status = %s, want %s", wknd, st, SessionClosedWeekend)
		}
	}
	for _, openDay := range []string{"2024-02-08", "2024-02-19", "2026-02-13", "2026-02-24"} {
		d := mustDateInCal(t, openDay, cal)
		if st := cal.SessionStatus(d); st != SessionOpen {
			t.Fatalf("%s status = %s, want %s", openDay, st, SessionOpen)
		}
	}
}

func TestWaveChinaNationalDay(t *testing.T) {
	cal := LookupCalendar("XSHE")
	closed := []string{
		"2024-10-01", "2024-10-02", "2024-10-03", "2024-10-04", "2024-10-07",
		"2025-10-01", "2025-10-08",
		"2026-10-01", "2026-10-07",
	}
	for _, day := range closed {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionClosedHoliday {
			t.Fatalf("%s status = %s, want %s", day, st, SessionClosedHoliday)
		}
	}
	for _, openDay := range []string{"2024-09-30", "2024-10-08"} {
		d := mustDateInCal(t, openDay, cal)
		if st := cal.SessionStatus(d); st != SessionOpen {
			t.Fatalf("%s status = %s, want %s", openDay, st, SessionOpen)
		}
	}
}

func TestWaveChinaMidAutumn(t *testing.T) {
	cal := LookupCalendar("XSHG")
	for _, day := range []string{"2024-09-16", "2024-09-17", "2025-10-06", "2026-09-25"} {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionClosedHoliday {
			t.Fatalf("%s status = %s, want %s", day, st, SessionClosedHoliday)
		}
	}
}

func TestWaveHongKongHoliday(t *testing.T) {
	cal := LookupCalendar("HKEX")
	closed := []string{
		// Pre-SWT Typhoon / Black Rainstorm full-day closures
		"2023-07-17", "2023-09-01", "2023-09-08", "2024-09-06",
		// Statutory HKEX holidays
		"2024-03-29", "2024-04-01", "2024-05-15", "2024-07-01",
		"2025-04-18", "2026-04-03", "2026-07-01",
	}
	for _, day := range closed {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionClosedHoliday {
			t.Fatalf("%s status = %s, want %s", day, st, SessionClosedHoliday)
		}
	}
}

func TestWaveHongKongHalfDay(t *testing.T) {
	cal := LookupCalendar("XHKG")
	for _, day := range []string{"2024-02-09", "2024-12-24", "2024-12-31", "2025-01-28", "2026-02-16", "2026-12-24", "2026-12-31"} {
		d := mustDateInCal(t, day, cal)
		if st := cal.SessionStatus(d); st != SessionHalfDay {
			t.Fatalf("%s status = %s, want %s", day, st, SessionHalfDay)
		}
		w, ok := cal.SessionWindowFor(d)
		if !ok || w.HasBreak || w.Close.In(cal.Loc).Hour() != 12 {
			t.Fatalf("%s HKEX half-day window = %+v (ok=%t), want 12:00 HKT no break", day, w, ok)
		}
		morn := time.Date(d.Year(), d.Month(), d.Day(), 11, 30, 0, 0, cal.Loc)
		got, st, ok := ResolveBarCloseTimeForSession("XHKG", "rth", "1h", morn)
		if !ok || st != SessionHalfDay || got.In(cal.Loc).Hour() != 12 || got.In(cal.Loc).Minute() != 0 {
			t.Fatalf("%s 11:30 1h close = %v (st=%s ok=%t), want 12:00 HKT", day, got.In(cal.Loc), st, ok)
		}
		aft := time.Date(d.Year(), d.Month(), d.Day(), 13, 0, 0, 0, cal.Loc)
		if _, _, ok := ResolveBarCloseTimeForSession("XHKG", "rth", "1h", aft); ok {
			t.Fatalf("%s afternoon bar on half day unexpectedly resolved", day)
		}
	}
}

func TestWaveCalendarUnknownRange(t *testing.T) {
	cases := []struct {
		calName, day string
	}{
		{"XSHG", "2019-12-31"},
		{"XSHE", "2027-01-04"},
		{"XHKG", "2027-01-04"},
		{"XNYS", "1997-12-31"},
		{"XNYS", "2028-01-03"},
	}
	for _, tc := range cases {
		cal := LookupCalendar(tc.calName)
		d := mustDateInCal(t, tc.day, cal)
		if st := cal.SessionStatus(d); st != SessionOutOfCoverage {
			t.Fatalf("%s %s status = %s, want %s", tc.calName, tc.day, st, SessionOutOfCoverage)
		}
		if _, st, ok := ResolveBarCloseTimeForSession(tc.calName, "rth", "1d", d); ok || st != SessionOutOfCoverage {
			t.Fatalf("%s %s resolved out of coverage: st=%s ok=%t", tc.calName, tc.day, st, ok)
		}
	}
	oocDay := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	_, err := NewMarketBars([]RawBar{{Time: oocDay.UnixMilli(), Open: 10, High: 11, Low: 9, Close: 10.5, Volume: 100}}, nil, oocDay.Add(24*time.Hour), oocDay.Add(24*time.Hour), MarketOpts{CalendarName: "XSHG"})
	if !errors.Is(err, ErrCalendarOutOfCoverage) {
		t.Fatalf("expected ErrCalendarOutOfCoverage, got %v", err)
	}
}

func TestWaveUnsupportedMarketCalendar(t *testing.T) {
	calNames := []string{"UNKNOWN", "TSE", "UNSUPPORTED", ""}
	for _, sym := range []string{"LSE:VOD", "TSE:7203", "CFE:VX1!"} {
		calNames = append(calNames, CalendarForSymbol(sym))
	}
	d := time.Date(2024, 6, 3, 12, 0, 0, 0, time.UTC)
	for _, calName := range calNames {
		cal := LookupCalendar(calName)
		if st := cal.SessionStatus(d); st != SessionUnsupported {
			t.Fatalf("%q status = %s, want %s", calName, st, SessionUnsupported)
		}
		if _, st, ok := ResolveBarCloseTimeForSession(calName, "", "1d", d); ok || st != SessionUnsupported {
			t.Fatalf("%q resolved unsupported: st=%s ok=%t", calName, st, ok)
		}
	}
	obs := time.Date(2024, 6, 4, 0, 0, 0, 0, time.UTC)
	_, err := NewMarketBars([]RawBar{{Time: time.Date(2024, 6, 3, 0, 0, 0, 0, time.UTC).UnixMilli(), Open: 10, High: 11, Low: 9, Close: 10.5}}, nil, obs, obs, MarketOpts{CalendarName: "LSE"})
	if !errors.Is(err, ErrUnsupportedCalendar) {
		t.Fatalf("expected ErrUnsupportedCalendar, got %v", err)
	}
}

func TestWaveCalendarRevisionInvalidation(t *testing.T) {
	daily := buildMarketDF(t, "2024-06-03", "2024-06-14", nil)
	cal := LookupCalendar("XNYS")
	asOf := time.Date(2024, 6, 12, 21, 0, 0, 0, time.UTC)
	obs := time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC)

	unclosedHourly := []RawBar{{
		Time:  time.Date(2024, 6, 12, 15, 30, 0, 0, cal.Loc).UTC().UnixMilli(),
		Open:  105,
		High:  106,
		Low:   104,
		Close: 105.5,
	}}
	// At 19:00 UTC (15:00 EDT), the 15:30 ET hourly bar has not opened yet.
	asOf15 := time.Date(2024, 6, 12, 19, 0, 0, 0, time.UTC)
	mbBase, err := NewMarketBars(daily, nil, obs, asOf15, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	mbWithFuture, err := NewMarketBars(daily, unclosedHourly, obs, asOf15, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	if mbBase.DataRevision != mbWithFuture.DataRevision {
		t.Fatalf("post-AsOf daily/hourly bars polluted DataRevision: %q vs %q", mbBase.DataRevision, mbWithFuture.DataRevision)
	}

	// Sub-cent historical modification at visible history must invalidate DataRevision.
	dailyEdited := append([]RawBar(nil), daily...)
	dailyEdited[2].Close += 0.0001
	mbEdited, err := NewMarketBars(dailyEdited, nil, obs, asOf, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	mbFull, err := NewMarketBars(daily, nil, obs, asOf, MarketOpts{CalendarName: "XNYS"})
	if err != nil {
		t.Fatal(err)
	}
	if mbEdited.DataRevision == mbFull.DataRevision {
		t.Fatalf("fine price edit did not invalidate DataRevision: %q", mbEdited.DataRevision)
	}
}

func TestWaveTimeSemanticsCalendarsDSTExtendedOvernightAndQuarterly(t *testing.T) {
	ny := LookupCalendar("XNYS").Loc
	sh := LookupCalendar("XSHG").Loc
	hk := LookupCalendar("XHKG").Loc

	// US ETH 04:00-20:00, half-day ETH close at 17:00, overnight cross-midnight & holiday night rejection.
	for _, tc := range []struct {
		name, cal, sess, iv, open, want string
		wantOK                          bool
	}{
		{"us eth premarket", "XNYS", "eth", "1h", "2024-06-03T04:00:00-04:00", "2024-06-03T05:00:00-04:00", true},
		{"us eth late", "XNYS", "eth", "1h", "2024-06-03T19:00:00-04:00", "2024-06-03T20:00:00-04:00", true},
		{"us half-day eth close", "XNYS", "eth", "1h", "2024-11-29T16:30:00-05:00", "2024-11-29T17:00:00-05:00", true},
		{"us overnight cross-midnight", "XNYS", "overnight", "1h", "2024-06-03T23:30:00-04:00", "2024-06-04T00:30:00-04:00", true},
		{"us overnight holiday eve reject", "XNYS", "overnight", "1h", "2024-07-03T20:00:00-04:00", "", false},
		{"us overnight weekend reject", "XNYS", "overnight", "1h", "2024-06-07T20:00:00-04:00", "", false},
		{"us dst spring intraday", "XNYS", "rth", "1h", "2024-03-11T09:30:00-04:00", "2024-03-11T10:30:00-04:00", true},
		{"us dst fall intraday", "XNYS", "rth", "1h", "2024-11-04T09:30:00-05:00", "2024-11-04T10:30:00-05:00", true},
		{"cn lunch break reject", "XSHG", "rth", "1h", "2024-06-03T11:30:00+08:00", "", false},
		{"cn afternoon bar", "XSHG", "rth", "1h", "2024-06-03T13:00:00+08:00", "2024-06-03T14:00:00+08:00", true},
		{"hk lunch break reject", "XHKG", "rth", "1h", "2024-06-03T12:00:00+08:00", "", false},
		{"hk late afternoon", "XHKG", "rth", "1h", "2024-06-03T15:30:00+08:00", "2024-06-03T16:00:00+08:00", true},
		{"cn local midnight daily non-lookahead", "XSHG", "", "1d", "2024-06-03T00:00:00+08:00", "2024-06-03T15:00:00+08:00", true},
		{"q1 2024 good friday quarter-end", "XNYS", "", "3M", "2024-01-02T00:00:00Z", "2024-03-28T16:00:00-04:00", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			openT, err := time.Parse(time.RFC3339, tc.open)
			if err != nil {
				t.Fatal(err)
			}
			got, _, ok := ResolveBarCloseTimeForSession(tc.cal, tc.sess, tc.iv, openT)
			if ok != tc.wantOK {
				t.Fatalf("ok=%t, want %t (got=%s)", ok, tc.wantOK, got)
			}
			if ok {
				wantT, err := time.Parse(time.RFC3339, tc.want)
				if err != nil {
					t.Fatal(err)
				}
				if !got.Equal(wantT) {
					t.Fatalf("got %s, want %s", got.In(ny), wantT)
				}
			}
		})
	}
	_ = sh
	_ = hk

	// CN local-midnight 00:00+08:00 daily bar excluded before 15:00+08:00 during replay.
	cnDay1 := time.Date(2024, 5, 31, 0, 0, 0, 0, sh)
	cnDay2 := time.Date(2024, 6, 3, 0, 0, 0, 0, sh)
	cnDaily := []RawBar{
		{Time: cnDay1.UnixMilli(), Open: 10, High: 10.5, Low: 9.8, Close: 10.2, Volume: 100},
		{Time: cnDay2.UnixMilli(), Open: 10.2, High: 10.8, Low: 10.1, Close: 10.7, Volume: 100},
	}
	obsLate := time.Date(2024, 6, 4, 0, 0, 0, 0, sh)
	asOfMidday := time.Date(2024, 6, 3, 11, 0, 0, 0, sh)
	mbCN, err := NewMarketBars(cnDaily, nil, obsLate, asOfMidday, MarketOpts{CalendarName: "XSHG"})
	if err != nil {
		t.Fatal(err)
	}
	if got := mbCN.Daily[len(mbCN.Daily)-1].date; got != "2024-05-31" {
		t.Fatalf("CN midday replay leaked unclosed 2024-06-03 bar stamped 00:00+08:00: got %s", got)
	}

	// :30-aligned extended hourly bars in loadExtendedHours + Analyze excludes future hourly bars.
	usDaily := buildMarketDF(t, "2024-05-20", "2024-06-14", nil)
	hStart := time.Date(2024, 6, 14, 9, 30, 0, 0, ny)
	var usHourly []RawBar
	for i := 0; i < 6; i++ {
		t0 := hStart.Add(time.Duration(i) * time.Hour)
		usHourly = append(usHourly, RawBar{
			Time:      t0.UnixMilli(),
			CloseTime: t0.Add(time.Hour).UnixMilli(),
			Open:      100, High: 101, Low: 99, Close: 100.5, Volume: 10,
		})
	}
	asOfUS := time.Date(2024, 6, 14, 12, 0, 0, 0, ny)
	obsUS := time.Date(2024, 6, 15, 0, 0, 0, 0, ny)
	mbETH, err := NewMarketBars(usDaily, usHourly, obsUS, asOfUS, MarketOpts{CalendarName: "XNYS", Extended: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(mbETH.Frames[Degree1H]) != 2 {
		t.Fatalf("expected 2 closed :30-aligned extended hourly bars before 12:00 ET, got %d", len(mbETH.Frames[Degree1H]))
	}
	// Mutate post-AsOf 14:30 hourly bar and verify Analyze stays byte-identical.
	resA, err := Analyze(AnalysisInput{
		Symbol: "US:SPY", Calendar: "XNYS", ExtendedHourly: true,
		ObservedAt: obsUS, AsOf: asOfUS, Daily: usDaily, Hourly: usHourly,
	}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	mutHourly := append([]RawBar(nil), usHourly...)
	mutHourly[5].High *= 5
	mutHourly[5].Close *= 4
	resB, err := Analyze(AnalysisInput{
		Symbol: "US:SPY", Calendar: "XNYS", ExtendedHourly: true,
		ObservedAt: obsUS, AsOf: asOfUS, Daily: usDaily, Hourly: mutHourly,
	}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if resA.DataRevision != resB.DataRevision || resA.LatestClose != resB.LatestClose {
		t.Fatalf("future hourly mutation altered Analyze result at replay AsOf: rev (%s,%s) price (%v,%v)",
			resA.DataRevision, resB.DataRevision, resA.LatestClose, resB.LatestClose)
	}
}

func TestWaveUS235ScheduleCutover(t *testing.T) {
	ny := LookupCalendar("XNYS").Loc

	for _, tc := range []struct {
		name, sess, open, want string
		wantOK                 bool
	}{
		{"pre-cutover 20:00 accepted", "eth", "2026-12-03T20:00:00-05:00", "2026-12-03T21:00:00-05:00", true},
		{"post-cutover 20:00 pause rejected", "eth", "2026-12-06T20:00:00-05:00", "", false},
		{"post-cutover 21:00 overnight accepted", "overnight", "2026-12-06T21:00:00-05:00", "2026-12-06T22:00:00-05:00", true},
		{"monday Pre session tag accepted", "Pre", "2026-12-07T04:00:00-05:00", "2026-12-07T05:00:00-05:00", true},
		{"monday Post session tag accepted", "Post", "2026-12-07T16:00:00-05:00", "2026-12-07T17:00:00-05:00", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			openT, err := time.Parse(time.RFC3339, tc.open)
			if err != nil {
				t.Fatal(err)
			}
			got, _, ok := ResolveBarCloseTimeForSession("XNYS", tc.sess, "1h", openT)
			if ok != tc.wantOK {
				t.Fatalf("ok=%t, want %t (got=%s)", ok, tc.wantOK, got)
			}
			if ok {
				wantT, err := time.Parse(time.RFC3339, tc.want)
				if err != nil {
					t.Fatal(err)
				}
				if !got.Equal(wantT) {
					t.Fatalf("got %s, want %s", got.In(ny), wantT)
				}
			}
		})
	}

	// loadExtendedHours filters flat V=0 maintenance bar at 2026-12-06 20:00 ET even with CloseTime set.
	daily := buildMarketDF(t, "2026-11-10", "2026-12-07", nil)
	fri19 := time.Date(2026, 12, 4, 19, 0, 0, 0, ny)
	sun20 := time.Date(2026, 12, 6, 20, 0, 0, 0, ny)
	sun21 := time.Date(2026, 12, 6, 21, 0, 0, 0, ny)
	hourly := []RawBar{
		{Time: fri19.UnixMilli(), CloseTime: fri19.Add(time.Hour).UnixMilli(), Open: 36.39, High: 36.51, Low: 36.10, Close: 36.11, Volume: 1443201, Session: "Post"},
		{Time: sun20.UnixMilli(), CloseTime: sun20.Add(time.Hour).UnixMilli(), Open: 36.11, High: 36.11, Low: 36.11, Close: 36.11, Volume: 0, Session: "Overnight"},
		{Time: sun21.UnixMilli(), CloseTime: sun21.Add(time.Hour).UnixMilli(), Open: 36.18, High: 38.81, Low: 35.61, Close: 38.05, Volume: 3622486, Session: "Overnight"},
	}
	asOf := time.Date(2026, 12, 6, 22, 0, 0, 0, ny)
	mb, err := NewMarketBars(daily, hourly, asOf, asOf, MarketOpts{CalendarName: "XNYS", Extended: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range mb.Frames[Degree1H] {
		if time.UnixMilli(b.Time).In(ny).Equal(sun20) {
			t.Fatalf("flat maintenance bar 20:00 ET leaked into 1H frames: %+v", b)
		}
	}
	if len(mb.Frames[Degree1H]) != 2 {
		t.Fatalf("got %d 1H bars, want 2 (19:00 + 21:00 ET)", len(mb.Frames[Degree1H]))
	}

	// FutureDates(Degree1H) skips 20:00-21:00 ET maintenance pause and opens future Sundays at 21:00 ET (end 22:00 ET).
	friLastEnd := time.Date(2026, 12, 11, 20, 0, 0, 0, ny)
	lastBar := Bar{CloseTime: friLastEnd.UnixMilli(), PeriodEnd: UTCLabel(friLastEnd.UTC())}
	future := mb.FutureDates(Degree1H, lastBar, 4)
	if len(future) != 4 {
		t.Fatalf("future dates = %v, want 4", future)
	}
	wantFirst := UTCLabel(time.Date(2026, 12, 13, 22, 0, 0, 0, ny).UTC())
	if future[0] != wantFirst {
		t.Fatalf("first future slot after Fri 20:00 close = %s, want %s (Sun 21:00->22:00 ET)", future[0], wantFirst)
	}
	// Mon 2026-12-14 19:00->20:00 ET must skip 20:00->21:00 ET maintenance pause and jump to 21:00->22:00 ET.
	mon19End := time.Date(2026, 12, 14, 20, 0, 0, 0, ny)
	monFuture := mb.FutureDates(Degree1H, Bar{CloseTime: mon19End.UnixMilli(), PeriodEnd: UTCLabel(mon19End.UTC())}, 2)
	wantAfterPause := UTCLabel(time.Date(2026, 12, 14, 22, 0, 0, 0, ny).UTC())
	if len(monFuture) < 1 || monFuture[0] != wantAfterPause {
		t.Fatalf("future slot after Mon 20:00 close = %v, want %s (skipping 20:00-21:00 pause)", monFuture, wantAfterPause)
	}
}
