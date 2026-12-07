package wave

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

// ErrNoDailyBars is returned when no valid trading-calendar daily bars remain after filtering.
var ErrNoDailyBars = errors.New("所选交易日历下没有可用日线。")

// ErrCalendarOutOfCoverage indicates historical bars fall outside verified offline exchange coverage.
var ErrCalendarOutOfCoverage = fmt.Errorf("%w（超出日历覆盖范围）", ErrNoDailyBars)

// ErrUnsupportedCalendar indicates the symbol's exchange calendar is unsupported and fails closed.
var ErrUnsupportedCalendar = fmt.Errorf("%w（不支持的市场交易日历）", ErrNoDailyBars)

var (
	locNY        = mustLoadLoc("America/New_York")
	locSH        = mustLoadLoc("Asia/Shanghai")
	locHK        = mustLoadLoc("Asia/Hong_Kong")
	locUTC       = time.UTC
	us235StartNY = time.Date(2026, 12, 6, 20, 0, 0, 0, locNY)
)

func mustLoadLoc(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// MarketOpts configures calendar, session, and causal cut semantics for MarketBars.
type MarketOpts struct {
	CalendarName     string
	Extended         bool // true when hourly series covers pre/post/overnight or 24h crypto
	HourlyObserved   time.Time
	StrictCalendar   bool // enforce holiday gap checks on non-XNYS calendars too
	SupportsIntraday bool
}

// CalendarSpec describes exchange trading hours, lunch breaks, holidays, coverage, and timezone.
type CalendarSpec struct {
	Name          string
	Loc           *time.Location
	Supports24H   bool
	CoverageStart string
	CoverageEnd   string
	Source        string
	UpdatedAt     string
}

// InCoverage reports whether YYYY-MM-DD day lies within this calendar's verified offline coverage window.
func (c CalendarSpec) InCoverage(day string) bool {
	if c.Supports24H || c.Name == "24/7" {
		return true
	}
	if c.Name == "" || c.Name == "UNSUPPORTED" || c.CoverageStart == "" || c.CoverageEnd == "" {
		return false
	}
	return day >= c.CoverageStart && day <= c.CoverageEnd
}

// LookupCalendar resolves an exchange calendar name ("XNYS", "XSHG", "XSHE", "XHKG", "24/7").
func LookupCalendar(name string) CalendarSpec {
	key := strings.ToUpper(strings.TrimSpace(name))
	switch key {
	case "24/7", "24X7", "CRYPTO":
		return CalendarSpec{Name: "24/7", Loc: locUTC, Supports24H: true, Source: "Continuous 24/7 UTC", UpdatedAt: calendarUpdatedAt}
	case "XSHG", "SSE":
		return CalendarSpec{Name: "XSHG", Loc: locSH, CoverageStart: cnHkCoverageStart, CoverageEnd: cnHkCoverageEnd, Source: "SSE Official Holiday Notices (2020-2026)", UpdatedAt: calendarUpdatedAt}
	case "XSHE", "SZSE":
		return CalendarSpec{Name: "XSHE", Loc: locSH, CoverageStart: cnHkCoverageStart, CoverageEnd: cnHkCoverageEnd, Source: "SZSE Official Holiday Notices (2020-2026)", UpdatedAt: calendarUpdatedAt}
	case "XHKG", "HKEX":
		return CalendarSpec{Name: "XHKG", Loc: locHK, CoverageStart: cnHkCoverageStart, CoverageEnd: cnHkCoverageEnd, Source: "HKEX Holiday Circulars & Weather Notices (2020-2026)", UpdatedAt: calendarUpdatedAt}
	case "XNYS", "NYSE", "NASDAQ", "AMEX", "XNAS":
		return CalendarSpec{Name: "XNYS", Loc: locNY, CoverageStart: xnysCoverageStart, CoverageEnd: xnysCoverageEnd, Source: "NYSE/NASDAQ Official Schedules (1998-2027)", UpdatedAt: calendarUpdatedAt}
	default:
		return CalendarSpec{Name: "UNSUPPORTED", Loc: locUTC, Source: "Unsupported Market (Fail-Closed)", UpdatedAt: calendarUpdatedAt}
	}
}

// CalendarForSymbol picks the default wave calendar for an OpenBar symbol.
func CalendarForSymbol(symbol string) string {
	switch {
	case strings.HasPrefix(symbol, "SSE:"):
		return "XSHG"
	case strings.HasPrefix(symbol, "SZSE:"):
		return "XSHE"
	case strings.HasPrefix(symbol, "HKEX:"):
		return "XHKG"
	case strings.HasPrefix(symbol, "US:"), strings.HasPrefix(symbol, "NASDAQ:"):
		return "XNYS"
	case !strings.Contains(symbol, ":"):
		// Spot/futures crypto tickers like BTCUSDT / ETHUSDT trade 24/7.
		return "24/7"
	case strings.HasPrefix(symbol, "BYBIT:"), strings.HasPrefix(symbol, "MEXC:"):
		return "24/7"
	default:
		prefix, _, _ := strings.Cut(symbol, ":")
		return "UNSUPPORTED:" + strings.ToUpper(prefix)
	}
}

func dateKey(y int, m time.Month, d int) int {
	return y*10000 + int(m)*100 + d
}

func formatDate(y int, m time.Month, d int) string {
	return fmt.Sprintf("%04d-%02d-%02d", y, int(m), d)
}

func parseDateUTC(label string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", label, time.UTC)
}

// easterSunday computes Gregorian Easter Sunday (Meeus/Jones/Butcher algorithm).
func easterSunday(year int) (time.Month, int) {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Month(month), day
}

func nthWeekday(year int, month time.Month, wd time.Weekday, n int) int {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC).Weekday()
	offset := (int(wd) - int(first) + 7) % 7
	return 1 + offset + (n-1)*7
}

func lastWeekday(year int, month time.Month, wd time.Weekday) int {
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	lastWD := time.Date(year, month, lastDay, 0, 0, 0, 0, time.UTC).Weekday()
	offset := (int(lastWD) - int(wd) + 7) % 7
	return lastDay - offset
}

func observedDate(year int, month time.Month, day int, allowSaturdayToFriday bool) (int, time.Month, int) {
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	switch t.Weekday() {
	case time.Saturday:
		if !allowSaturdayToFriday {
			return 0, 0, 0
		}
		t = t.AddDate(0, 0, -1)
	case time.Sunday:
		t = t.AddDate(0, 0, 1)
	}
	return t.Year(), t.Month(), t.Day()
}

var nyseSpecialClosures = map[int]bool{
	20010911: true, 20010912: true, 20010913: true, 20010914: true,
	20040611: true,                 // Reagan
	20070102: true,                 // Ford
	20121029: true, 20121030: true, // Sandy
	20181205: true, // George H.W. Bush
	20250109: true, // Jimmy Carter
}

func isNYSEHoliday(t time.Time) bool {
	wd := t.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return true
	}
	y, m, d := t.Year(), t.Month(), t.Day()
	key := dateKey(y, m, d)
	if nyseSpecialClosures[key] {
		return true
	}

	// New Year's Day (if Jan 1 is Sat, Friday Dec 31 is open per NYSE Rule 7.2)
	if oy, om, od := observedDate(y, time.January, 1, false); oy != 0 && dateKey(oy, om, od) == key {
		return true
	}
	// MLK Jr. Day (since 1998): 3rd Monday in January
	if y >= 1998 && m == time.January && d == nthWeekday(y, time.January, time.Monday, 3) {
		return true
	}
	// Washington's Birthday / Presidents' Day: 3rd Monday in February
	if m == time.February && d == nthWeekday(y, time.February, time.Monday, 3) {
		return true
	}
	// Good Friday: Easter Sunday - 2 days
	em, ed := easterSunday(y)
	gf := time.Date(y, em, ed, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -2)
	if gf.Month() == m && gf.Day() == d {
		return true
	}
	// Memorial Day: last Monday in May
	if m == time.May && d == lastWeekday(y, time.May, time.Monday) {
		return true
	}
	// Juneteenth (since 2022)
	if y >= 2022 {
		if oy, om, od := observedDate(y, time.June, 19, true); dateKey(oy, om, od) == key {
			return true
		}
	}
	// Independence Day (July 4)
	if oy, om, od := observedDate(y, time.July, 4, true); dateKey(oy, om, od) == key {
		return true
	}
	// Labor Day: 1st Monday in September
	if m == time.September && d == nthWeekday(y, time.September, time.Monday, 1) {
		return true
	}
	// Thanksgiving Day: 4th Thursday in November
	if m == time.November && d == nthWeekday(y, time.November, time.Thursday, 4) {
		return true
	}
	// Christmas Day (Dec 25)
	if oy, om, od := observedDate(y, time.December, 25, true); dateKey(oy, om, od) == key {
		return true
	}
	return false
}

func isNYSEEarlyClose(t time.Time) bool {
	if isNYSEHoliday(t) {
		return false
	}
	y, m, d := t.Year(), t.Month(), t.Day()
	wd := t.Weekday()
	// Day after Thanksgiving
	if m == time.November && wd == time.Friday && d == nthWeekday(y, time.November, time.Thursday, 4)+1 {
		return true
	}
	// Day before Independence Day (July 3 when Mon-Thu or Fri? If July 4 is Sat, July 3 is holiday; if Mon, July 1 is full day)
	if m == time.July && d == 3 && wd >= time.Monday && wd <= time.Thursday {
		return true
	}
	// Christmas Eve (Dec 24 when Mon-Thu; if Dec 25 is Sat, Dec 24 is holiday; if Sun, Dec 23 Fri is full day)
	if m == time.December && d == 24 && wd >= time.Monday && wd <= time.Thursday {
		return true
	}
	return false
}

// SessionWindow describes the regular trading open, close, and optional midday break in UTC.
type SessionWindow struct {
	Date       string
	Open       time.Time
	Close      time.Time
	HasBreak   bool
	BreakStart time.Time
	BreakEnd   time.Time
}

// SessionStatus returns the authoritative status for date (in c.Loc), failing closed outside coverage.
func (c CalendarSpec) SessionStatus(date time.Time) CalendarSessionStatus {
	if c.Name == "" || c.Name == "UNSUPPORTED" {
		return SessionUnsupported
	}
	if c.Supports24H || c.Name == "24/7" {
		return SessionOpen
	}
	y, m, d := date.Year(), date.Month(), date.Day()
	label := formatDate(y, m, d)
	if !c.InCoverage(label) {
		return SessionOutOfCoverage
	}
	wd := date.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return SessionClosedWeekend
	}
	key := dateKey(y, m, d)
	switch c.Name {
	case "XSHG", "XSHE":
		if cnEquityHolidays[key] {
			return SessionClosedHoliday
		}
		return SessionOpen
	case "XHKG":
		if hkexHolidays[key] {
			return SessionClosedHoliday
		}
		if hkexHalfDays[key] {
			return SessionHalfDay
		}
		return SessionOpen
	case "XNYS":
		if isNYSEHoliday(date) {
			return SessionClosedHoliday
		}
		if isNYSEEarlyClose(date) {
			return SessionHalfDay
		}
		return SessionOpen
	default:
		return SessionUnsupported
	}
}

func (c CalendarSpec) buildSessionWindow(date time.Time, status CalendarSessionStatus) SessionWindow {
	y, m, d := date.Year(), date.Month(), date.Day()
	label := formatDate(y, m, d)
	switch c.Name {
	case "24/7":
		open := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		return SessionWindow{Date: label, Open: open, Close: open.Add(24 * time.Hour)}
	case "XSHG", "XSHE":
		open := time.Date(y, m, d, 9, 30, 0, 0, c.Loc).UTC()
		bStart := time.Date(y, m, d, 11, 30, 0, 0, c.Loc).UTC()
		bEnd := time.Date(y, m, d, 13, 0, 0, 0, c.Loc).UTC()
		closeT := time.Date(y, m, d, 15, 0, 0, 0, c.Loc).UTC()
		return SessionWindow{Date: label, Open: open, Close: closeT, HasBreak: true, BreakStart: bStart, BreakEnd: bEnd}
	case "XHKG":
		open := time.Date(y, m, d, 9, 30, 0, 0, c.Loc).UTC()
		if status == SessionHalfDay {
			closeT := time.Date(y, m, d, 12, 0, 0, 0, c.Loc).UTC()
			return SessionWindow{Date: label, Open: open, Close: closeT}
		}
		bStart := time.Date(y, m, d, 12, 0, 0, 0, c.Loc).UTC()
		bEnd := time.Date(y, m, d, 13, 0, 0, 0, c.Loc).UTC()
		closeT := time.Date(y, m, d, 16, 0, 0, 0, c.Loc).UTC()
		return SessionWindow{Date: label, Open: open, Close: closeT, HasBreak: true, BreakStart: bStart, BreakEnd: bEnd}
	case "XNYS":
		open := time.Date(y, m, d, 9, 30, 0, 0, c.Loc).UTC()
		closeHour := 16
		if status == SessionHalfDay {
			closeHour = 13
		}
		closeT := time.Date(y, m, d, closeHour, 0, 0, 0, c.Loc).UTC()
		return SessionWindow{Date: label, Open: open, Close: closeT}
	default:
		return SessionWindow{}
	}
}

// SessionWindowFor returns the trading session bounds for date (YYYY-MM-DD in cal.Loc),
// or (_, false) if the exchange is closed or outside verified calendar coverage.
func (c CalendarSpec) SessionWindowFor(date time.Time) (SessionWindow, bool) {
	status := c.SessionStatus(date)
	if status != SessionOpen && status != SessionHalfDay {
		return SessionWindow{}, false
	}
	return c.buildSessionWindow(date, status), true
}

// projectedSessionWindowFor returns forward-only projected session dates for scenario
// future-date axes beyond CoverageEnd without relaxing historical SessionWindowFor validation.
func (c CalendarSpec) projectedSessionWindowFor(date time.Time) (SessionWindow, bool) {
	y, m, d := date.Year(), date.Month(), date.Day()
	label := formatDate(y, m, d)
	if c.InCoverage(label) {
		return c.SessionWindowFor(date)
	}
	if c.Name == "" || c.Name == "UNSUPPORTED" || label <= c.CoverageEnd {
		return SessionWindow{}, false
	}
	wd := date.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return SessionWindow{}, false
	}
	if c.Name == "XNYS" {
		if isNYSEHoliday(date) {
			return SessionWindow{}, false
		}
		status := SessionOpen
		if isNYSEEarlyClose(date) {
			status = SessionHalfDay
		}
		return c.buildSessionWindow(date, status), true
	}
	return c.buildSessionWindow(date, SessionOpen), true
}

func isExtendedSessionTag(session string) bool {
	switch strings.ToLower(strings.TrimSpace(session)) {
	case "eth", "extended", "overnight", "all", "pre", "post":
		return true
	default:
		return false
	}
}

func calendarDateForOpen(cal CalendarSpec, open time.Time) time.Time {
	if open.UnixMilli()%86_400_000 == 0 {
		u := open.UTC()
		return time.Date(u.Year(), u.Month(), u.Day(), 12, 0, 0, 0, cal.Loc)
	}
	local := open.In(cal.Loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, cal.Loc)
}

// ResolveBarCloseTime derives the earliest completion time for a standard RTH
// calendar bar. It returns false when the bar's session or interval is not
// represented by OpenBar's verified calendar model.
func ResolveBarCloseTime(calendarName, interval string, open time.Time) (time.Time, bool) {
	t, _, ok := ResolveBarCloseTimeForSession(calendarName, "", interval, open)
	return t, ok
}

// ResolveBarCloseTimeForSession derives the earliest completion time for a bar
// under the specified calendar and session ("rth", "eth", "overnight", "all", "default").
func ResolveBarCloseTimeForSession(calendarName, session, interval string, open time.Time) (time.Time, CalendarSessionStatus, bool) {
	cal := LookupCalendar(calendarName)
	if cal.Name == "UNSUPPORTED" {
		return time.Time{}, SessionUnsupported, false
	}
	open = open.UTC()
	key := strings.TrimSpace(interval)

	if cal.Supports24H {
		if span, ok := fixedWaveInterval(key); ok {
			if span == 0 {
				return resolveCalendarPeriodClose(cal, key, open)
			}
			return open.Add(span), SessionOpen, true
		}
		return time.Time{}, SessionOpen, false
	}

	if key == "1d" || key == "1D" || key == "d" || key == "day" {
		local := calendarDateForOpen(cal, open)
		status := cal.SessionStatus(local)
		if status != SessionOpen && status != SessionHalfDay {
			return time.Time{}, status, false
		}
		return cal.buildSessionWindow(local, status).Close, status, true
	}

	if span, ok := fixedWaveInterval(key); ok && span > 0 {
		if cal.Name == "XNYS" && isExtendedSessionTag(session) {
			return resolveUSExtendedIntradayClose(cal, open, span)
		}
		local := open.In(cal.Loc)
		status := cal.SessionStatus(local)
		if status != SessionOpen && status != SessionHalfDay {
			return time.Time{}, status, false
		}
		w := cal.buildSessionWindow(local, status)
		if open.Before(w.Open) || !open.Before(w.Close) {
			return time.Time{}, status, false
		}
		end, valid := addTradingDuration(w, open, span)
		return end, status, valid
	}
	return resolveCalendarPeriodClose(cal, key, open)
}

func resolveUSExtendedIntradayClose(cal CalendarSpec, open time.Time, span time.Duration) (time.Time, CalendarSessionStatus, bool) {
	local := open.In(cal.Loc)
	y, m, d := local.Year(), local.Month(), local.Day()
	hour := local.Hour()

	ethCloseFor := func(day time.Time, st CalendarSessionStatus) time.Time {
		closeHour := 20
		if st == SessionHalfDay {
			closeHour = 17
		}
		return time.Date(day.Year(), day.Month(), day.Day(), closeHour, 0, 0, 0, cal.Loc).UTC()
	}

	// From 2026-12-06 20:00 ET onward, US equities follow 23/5 trading:
	// 20:00-21:00 ET is a daily maintenance pause (closed) and overnight
	// continuation starts at 21:00 ET belonging to the next NYSE session (T+1).
	overnightStart := 20
	if !local.Before(us235StartNY) {
		if hour == 20 {
			today := time.Date(y, m, d, 12, 0, 0, 0, cal.Loc)
			return time.Time{}, cal.SessionStatus(today), false
		}
		overnightStart = 21
	}
	if hour >= overnightStart {
		nextDay := time.Date(y, m, d+1, 12, 0, 0, 0, cal.Loc)
		nextStatus := cal.SessionStatus(nextDay)
		if nextStatus != SessionOpen && nextStatus != SessionHalfDay {
			return time.Time{}, nextStatus, false
		}
		end := open.Add(span)
		limit := ethCloseFor(nextDay, nextStatus)
		if end.After(limit) {
			end = limit
		}
		return end, nextStatus, end.After(open)
	}

	today := time.Date(y, m, d, 12, 0, 0, 0, cal.Loc)
	status := cal.SessionStatus(today)
	if status != SessionOpen && status != SessionHalfDay {
		return time.Time{}, status, false
	}
	limit := ethCloseFor(today, status)
	if !open.Before(limit) {
		return time.Time{}, status, false
	}
	end := open.Add(span)
	if end.After(limit) {
		end = limit
	}
	return end, status, end.After(open)
}

func fixedWaveInterval(key string) (time.Duration, bool) {
	switch key {
	case "1m":
		return time.Minute, true
	case "5m":
		return 5 * time.Minute, true
	case "15m":
		return 15 * time.Minute, true
	case "30m":
		return 30 * time.Minute, true
	case "1h", "1H", "60":
		return time.Hour, true
	case "4h", "4H", "240":
		return 4 * time.Hour, true
	case "1d", "1D", "d", "day", "1w", "1W", "w", "week", "1M", "M", "1mth", "month", "3M", "3mth", "quarter":
		return 0, true
	}
	if len(key) > 1 {
		n, err := strconv.Atoi(key[:len(key)-1])
		if err == nil && n > 0 {
			switch key[len(key)-1] {
			case 'm':
				return time.Duration(n) * time.Minute, true
			case 'h':
				return time.Duration(n) * time.Hour, true
			}
		}
	}
	return 0, false
}

func addTradingDuration(w SessionWindow, open time.Time, span time.Duration) (time.Time, bool) {
	if !w.HasBreak {
		end := open.Add(span)
		if end.After(w.Close) {
			end = w.Close
		}
		return end, end.After(open)
	}
	// Clip morning bars at midday BreakStart (matching SessionSlots and market/listed.go),
	// and never admit bars that start inside the lunch halt.
	if open.Before(w.BreakStart) {
		end := open.Add(span)
		if end.After(w.BreakStart) {
			end = w.BreakStart
		}
		return end, end.After(open)
	}
	if open.Before(w.BreakEnd) {
		return time.Time{}, false
	}
	end := open.Add(span)
	if end.After(w.Close) {
		end = w.Close
	}
	return end, end.After(open)
}

func resolveCalendarPeriodClose(cal CalendarSpec, key string, open time.Time) (time.Time, CalendarSessionStatus, bool) {
	local := calendarDateForOpen(cal, open)
	start := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, cal.Loc)
	var end time.Time
	switch key {
	case "1d", "1D", "d", "day":
		end = start
	case "1w", "1W", "w", "week":
		last := time.Friday
		if cal.Supports24H {
			last = time.Sunday
		}
		offset := (int(last) - int(start.Weekday()) + 7) % 7
		end = start.AddDate(0, 0, offset)
	case "1M", "M", "1mth", "month":
		end = time.Date(start.Year(), start.Month()+1, 0, 12, 0, 0, 0, cal.Loc)
	case "3M", "3mth", "quarter":
		month := ((int(start.Month())-1)/3 + 1) * 3
		end = time.Date(start.Year(), time.Month(month)+1, 0, 12, 0, 0, 0, cal.Loc)
	default:
		return time.Time{}, SessionUnsupported, false
	}
	lastStatus := cal.SessionStatus(end)
	for day := end; !day.Before(start); day = day.AddDate(0, 0, -1) {
		st := cal.SessionStatus(day)
		if st == SessionOpen || st == SessionHalfDay {
			return cal.buildSessionWindow(day, st).Close, st, true
		}
		if st == SessionOutOfCoverage {
			lastStatus = SessionOutOfCoverage
		}
	}
	return time.Time{}, lastStatus, false
}

type slotPair struct {
	start time.Time
	end   time.Time
}

// Start returns the slot start timestamp.
func (s slotPair) Start() time.Time { return s.start }

// End returns the slot close timestamp.
func (s slotPair) End() time.Time { return s.end }

// SessionSlots splits a SessionWindow into hourly trading slots matching WaveDesk session_slots.
func SessionSlots(w SessionWindow) []slotPair {
	type part struct{ begin, end time.Time }
	parts := []part{{w.Open, w.Close}}
	if w.HasBreak {
		parts = []part{{w.Open, w.BreakStart}, {w.BreakEnd, w.Close}}
	}
	var slots []slotPair
	for _, p := range parts {
		for start := p.begin; start.Before(p.end); start = start.Add(time.Hour) {
			end := start.Add(time.Hour)
			if end.After(p.end) {
				end = p.end
			}
			slots = append(slots, slotPair{start: start, end: end})
		}
	}
	return slots
}

// UTCLabel formats a UTC timestamp as YYYY-MM-DDTHH:MM:SSZ.
func UTCLabel(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

func validOHLCV(b RawBar) bool {
	for _, v := range []float64{b.Open, b.High, b.Low, b.Close} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return false
		}
	}
	if math.IsNaN(b.Volume) || math.IsInf(b.Volume, 0) {
		return false
	}
	bodyTop := max(b.Open, b.Close)
	bodyBottom := min(b.Open, b.Close)
	return b.High >= bodyTop-1e-8 && b.Low <= bodyBottom+1e-8 && b.High >= b.Low
}

// NormalizeBars sorts bars chronologically, deduplicates timestamps (keeping latest),
// drops invalid OHLCV rows, clamps negative volume to zero, and returns diagnostics.
func NormalizeBars(raw []RawBar, hourly bool, loc *time.Location) ([]RawBar, DataQuality) {
	if loc == nil {
		loc = time.UTC
	}
	var q DataQuality
	type keyedBar struct {
		key int64
		bar RawBar
		ord int
	}
	items := make([]keyedBar, 0, len(raw))
	var prevT int64
	for idx, b := range raw {
		if !validOHLCV(b) {
			q.InvalidDropped++
			continue
		}
		if b.Volume < 0 {
			b.Volume = 0
		}
		key := b.Time
		if !hourly {
			var dayTime time.Time
			if b.Time%86_400_000 == 0 {
				dayTime = time.UnixMilli(b.Time).UTC()
			} else {
				dayTime = time.UnixMilli(b.Time).In(loc)
			}
			dayUTC := time.Date(dayTime.Year(), dayTime.Month(), dayTime.Day(), 0, 0, 0, 0, time.UTC)
			key = dayUTC.UnixMilli()
			b.Time = key
		}
		if len(items) > 0 && key < prevT {
			q.OutOfOrderFixed++
		}
		prevT = key
		items = append(items, keyedBar{key: key, bar: b, ord: idx})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return items[i].ord < items[j].ord
	})
	deduped := make([]RawBar, 0, len(items))
	for i, it := range items {
		if len(deduped) > 0 && it.key == items[i-1].key {
			// Keep last duplicate entry.
			deduped[len(deduped)-1] = it.bar
			q.DuplicateDropped++
			continue
		}
		deduped = append(deduped, it.bar)
	}
	return deduped, q
}

// ComputeDataRevision returns a short SHA-256 fingerprint of normalized daily and hourly OHLCV bars.
func ComputeDataRevision(daily, hourly []RawBar) string {
	return ComputeDataRevisionAll(daily, hourly, nil)
}

// ComputeDataRevisionAll returns a short SHA-256 fingerprint across daily, hourly, and optional sub-hour inputs.
func ComputeDataRevisionAll(daily, hourly []RawBar, intraday map[Degree][]RawBar) string {
	h := sha256.New()
	writeBars := func(tag string, list []RawBar) {
		fmt.Fprintf(h, "%s:%d|", tag, len(list))
		for _, b := range list {
			fmt.Fprintf(h, "%d:%d:%s:%s:%s:%s:%s:%s:%s|",
				b.Time, b.CloseTime,
				strconv.FormatFloat(b.Open, 'g', -1, 64),
				strconv.FormatFloat(b.High, 'g', -1, 64),
				strconv.FormatFloat(b.Low, 'g', -1, 64),
				strconv.FormatFloat(b.Close, 'g', -1, 64),
				strconv.FormatFloat(b.Volume, 'g', -1, 64),
				b.Session, b.Source)
		}
	}
	writeBars("D", daily)
	writeBars("H", hourly)
	if len(intraday) > 0 {
		degs := make([]string, 0, len(intraday))
		for d := range intraday {
			degs = append(degs, string(d))
		}
		sort.Strings(degs)
		for _, d := range degs {
			writeBars("I:"+d, intraday[Degree(d)])
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// ComputeAnalysisRevision binds the full timeframe bars to their source and temporal context.
func ComputeAnalysisRevision(dataRevision, dataSource, calendarVersion, session, adjustment string, asOf int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%s|%d", dataRevision, dataSource, calendarVersion, session, adjustment, asOf)
	return hex.EncodeToString(h.Sum(nil)[:12])
}

type hourGroup struct {
	periodEnd string
	bars      []Bar
}

type dailyRow struct {
	date string
	day  time.Time
	bar  RawBar
}

// MarketBars models session-aware multi-degree resampled bars with strict causal cutoff.
type MarketBars struct {
	Cal                CalendarSpec
	AsOf               time.Time
	Observed           time.Time
	HourlyObserved     time.Time
	Extended           bool
	HasHourly          bool
	Daily              []dailyRow
	Sessions           []SessionWindow
	SessionByDate      map[string]SessionWindow
	FinalClosedSession string
	Frames             map[Degree][]Bar
	HourPrices         []PriceBar
	HourGroups         []hourGroup
	HourlyCoverage     *HourlyCoverage
	Quality            DataQuality
	CalendarStatus     string
	OmittedPeriods     map[string]bool
	DataRevision       string
	StrictCalendar     bool

	periodEnds     map[Degree]map[string]string
	futureSessions []SessionWindow
}

func periodBucketEndpoint(day time.Time, level Degree) string {
	switch level {
	case Degree3M:
		qMonth := ((int(day.Month())-1)/3)*3 + 3
		end := time.Date(day.Year(), time.Month(qMonth)+1, 0, 0, 0, 0, 0, time.UTC)
		return end.Format("2006-01-02")
	case Degree1M:
		end := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		return end.Format("2006-01-02")
	case Degree1W:
		offset := (5 - int(day.Weekday()) + 7) % 7
		end := day.AddDate(0, 0, offset)
		return end.Format("2006-01-02")
	default:
		return day.Format("2006-01-02")
	}
}

// NewMarketBars builds a causal multi-timeframe MarketBars model from daily and optional hourly bars.
func NewMarketBars(dailyRaw, hourlyRaw []RawBar, observedAt, asOf time.Time, opts MarketOpts) (*MarketBars, error) {
	cal := LookupCalendar(opts.CalendarName)
	asOfUTC := asOf.UTC()
	obsUTC := observedAt.UTC()
	observed := obsUTC
	if asOfUTC.Before(obsUTC) {
		observed = asOfUTC
	}

	todayLocal := asOfUTC.In(cal.Loc).Format("2006-01-02")
	historical := asOfUTC.Before(obsUTC)
	hourlyObs := obsUTC
	if !opts.HourlyObserved.IsZero() {
		hourlyObs = opts.HourlyObserved.UTC()
	}
	if asOfUTC.Before(hourlyObs) {
		hourlyObs = asOfUTC
	}
	historicalHourly := (!opts.HourlyObserved.IsZero() && asOfUTC.Before(opts.HourlyObserved.UTC())) ||
		(opts.HourlyObserved.IsZero() && historical)

	// Filter bars strictly past AsOf before NormalizeBars so future invalid/duplicate
	// bars never leak into DataQuality or DataRevision.
	asOfMs := asOfUTC.UnixMilli()
	hourlyObsMs := hourlyObs.UnixMilli()
	calStatus := string(SessionOpen)
	if cal.Name == "UNSUPPORTED" {
		calStatus = string(SessionUnsupported)
	}
	outOfCoverageCount := 0
	preDaily := make([]RawBar, 0, len(dailyRaw))
	for _, b := range dailyRaw {
		var dayTime time.Time
		if b.Time%86_400_000 == 0 {
			dayTime = time.UnixMilli(b.Time).UTC()
		} else {
			dayTime = time.UnixMilli(b.Time).In(cal.Loc)
		}
		label := dayTime.Format("2006-01-02")
		if label > todayLocal {
			continue
		}
		if !cal.Supports24H && cal.Name != "UNSUPPORTED" && !cal.InCoverage(label) {
			outOfCoverageCount++
		}
		if historical {
			if b.CloseTime > 0 && b.CloseTime > asOfMs {
				continue
			}
			dayUTC := time.Date(dayTime.Year(), dayTime.Month(), dayTime.Day(), 0, 0, 0, 0, time.UTC)
			if w, ok := cal.SessionWindowFor(dayUTC); ok && w.Close.After(asOfUTC) {
				continue
			}
		}
		preDaily = append(preDaily, b)
	}
	preHourly := make([]RawBar, 0, len(hourlyRaw))
	for _, b := range hourlyRaw {
		if b.Time >= hourlyObsMs {
			continue
		}
		if historicalHourly {
			if b.CloseTime > 0 && b.CloseTime > hourlyObsMs {
				continue
			}
			if b.CloseTime == 0 {
				sess := b.Session
				if sess == "" && opts.Extended {
					sess = "eth"
				}
				if closeAt, _, ok := ResolveBarCloseTimeForSession(cal.Name, sess, "1h", time.UnixMilli(b.Time)); ok && closeAt.UnixMilli() > hourlyObsMs {
					continue
				}
			}
		}
		if !cal.Supports24H && cal.Name != "UNSUPPORTED" {
			hLabel := time.UnixMilli(b.Time).In(cal.Loc).Format("2006-01-02")
			if !cal.InCoverage(hLabel) {
				outOfCoverageCount++
			}
		}
		preHourly = append(preHourly, b)
	}

	normDaily, qD := NormalizeBars(preDaily, false, cal.Loc)
	normHourly, qH := NormalizeBars(preHourly, true, cal.Loc)
	q := DataQuality{
		DuplicateDropped: qD.DuplicateDropped + qH.DuplicateDropped,
		InvalidDropped:   qD.InvalidDropped + qH.InvalidDropped,
		OutOfOrderFixed:  qD.OutOfOrderFixed + qH.OutOfOrderFixed,
	}
	if outOfCoverageCount > 0 {
		calStatus = string(SessionOutOfCoverage)
		q.Warnings = append(q.Warnings, fmt.Sprintf("calendar %s coverage (%s..%s) exceeded by %d input bar(s); excluded fail-closed",
			cal.Name, cal.CoverageStart, cal.CoverageEnd, outOfCoverageCount))
	}
	if cal.Name == "UNSUPPORTED" {
		return nil, ErrUnsupportedCalendar
	}
	if len(normDaily) == 0 {
		if outOfCoverageCount > 0 {
			return nil, ErrCalendarOutOfCoverage
		}
		return nil, ErrNoDailyBars
	}

	firstDay := time.UnixMilli(normDaily[0].Time).UTC()
	lastCalDay := time.Date(asOfUTC.Year()+4, 12, 31, 0, 0, 0, 0, time.UTC)
	startCalDay := time.Date(firstDay.Year()-1, 1, 1, 0, 0, 0, 0, time.UTC)

	sessions := make([]SessionWindow, 0, int(lastCalDay.Sub(startCalDay)/(24*time.Hour)))
	futureSessions := make([]SessionWindow, 0, int(lastCalDay.Sub(startCalDay)/(24*time.Hour)))
	sessionByDate := make(map[string]SessionWindow, 4096)
	for d := startCalDay; !d.After(lastCalDay); d = d.AddDate(0, 0, 1) {
		if w, ok := cal.SessionWindowFor(d); ok {
			sessions = append(sessions, w)
			sessionByDate[w.Date] = w
		}
		if fw, ok := cal.projectedSessionWindowFor(d); ok {
			futureSessions = append(futureSessions, fw)
		}
	}

	filteredDaily := make([]dailyRow, 0, len(normDaily))
	visibleDailyRaw := make([]RawBar, 0, len(normDaily))
	for _, b := range normDaily {
		dt := time.UnixMilli(b.Time).UTC()
		label := dt.Format("2006-01-02")
		if label > todayLocal {
			continue
		}
		w, ok := sessionByDate[label]
		if !ok {
			continue
		}
		if historical && w.Close.After(asOfUTC) {
			continue
		}
		filteredDaily = append(filteredDaily, dailyRow{date: label, day: dt, bar: b})
		visibleDailyRaw = append(visibleDailyRaw, b)
	}
	if len(filteredDaily) == 0 {
		if outOfCoverageCount > 0 {
			return nil, ErrCalendarOutOfCoverage
		}
		return nil, ErrNoDailyBars
	}

	finalClosed := ""
	for _, w := range sessions {
		if !w.Close.After(observed) {
			finalClosed = w.Date
		}
	}

	periodEnds := make(map[Degree]map[string]string, 3)
	for _, lvl := range []Degree{Degree3M, Degree1M, Degree1W} {
		ends := make(map[string]string)
		for _, w := range sessions {
			d, _ := parseDateUTC(w.Date)
			ep := periodBucketEndpoint(d, lvl)
			ends[ep] = w.Date // sessions sorted chronologically, so last wins
		}
		periodEnds[lvl] = ends
	}

	mb := &MarketBars{
		Cal:                cal,
		AsOf:               asOfUTC,
		Observed:           observed,
		HourlyObserved:     hourlyObs,
		Extended:           opts.Extended,
		Daily:              filteredDaily,
		Sessions:           sessions,
		SessionByDate:      sessionByDate,
		FinalClosedSession: finalClosed,
		Frames:             make(map[Degree][]Bar, 6),
		Quality:            q,
		CalendarStatus:     calStatus,
		OmittedPeriods:     make(map[string]bool),
		DataRevision:       ComputeDataRevision(visibleDailyRaw, normHourly),
		StrictCalendar:     opts.StrictCalendar,
		periodEnds:         periodEnds,
		futureSessions:     futureSessions,
	}

	for _, lvl := range DailyDegrees {
		mb.Frames[lvl] = mb.Sample(lvl, "", "")
	}

	if len(normHourly) > 0 {
		mb.HasHourly = true
		if opts.Extended {
			mb.loadExtendedHours(normHourly, hourlyObs, historicalHourly)
		} else {
			mb.loadRegularHours(normHourly, obsUTC, opts.HourlyObserved)
		}
	}
	mb.Frames[Degree4H] = mb.SampleFourHours("", "", false)

	for k := range mb.OmittedPeriods {
		if strings.HasPrefix(k, "4H:") {
			mb.Quality.Omitted4H++
		} else {
			mb.Quality.OmittedDaily++
		}
	}

	return mb, nil
}

func (m *MarketBars) loadExtendedHours(hourly []RawBar, observed time.Time, historical bool) {
	groups := make(map[string][]Bar)
	var groupKeys []string
	var used []time.Time
	var hourlyBars []Bar
	var hourPrices []PriceBar

	for _, b := range hourly {
		start := time.UnixMilli(b.Time).UTC()
		local := start.In(m.Cal.Loc)
		if m.Cal.Name == "XNYS" && !local.Before(us235StartNY) && local.Hour() == 20 &&
			b.Volume <= 0 && b.Open == b.High && b.High == b.Low && b.Low == b.Close {
			continue
		}
		var end time.Time
		if b.CloseTime > b.Time {
			end = time.UnixMilli(b.CloseTime).UTC()
		} else if resolved, _, ok := ResolveBarCloseTimeForSession(m.Cal.Name, "eth", "1h", start); ok {
			end = resolved.UTC()
		} else if m.Cal.Supports24H {
			end = start.Add(time.Hour)
		} else {
			continue
		}
		if !start.Before(observed) || (historical && end.After(observed)) {
			continue
		}
		label := UTCLabel(end)
		bar := Bar{
			Time:      b.Time,
			CloseTime: end.UnixMilli(),
			Label:     label,
			PeriodEnd: label,
			Open:      b.Open,
			High:      b.High,
			Low:       b.Low,
			Close:     b.Close,
			Volume:    b.Volume,
			HighOn:    label,
			LowOn:     label,
			HighTime:  b.Time,
			LowTime:   b.Time,
			IsForming: end.After(observed),
			Session:   b.Session,
			Source:    b.Source,
		}
		hourlyBars = append(hourlyBars, bar)
		hourPrices = append(hourPrices, PriceBar{
			Time: label, TimeMs: end.UnixMilli(), Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume,
		})
		used = append(used, local)

		wallHour := ((local.Hour() / 4) + 1) * 4
		var wallEnd time.Time
		if wallHour >= 24 {
			nextDay := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, m.Cal.Loc).AddDate(0, 0, 1)
			wallEnd = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 0, 0, 0, 0, m.Cal.Loc)
		} else {
			wallEnd = time.Date(local.Year(), local.Month(), local.Day(), wallHour, 0, 0, 0, m.Cal.Loc)
		}
		groupEnd := UTCLabel(wallEnd.UTC())
		if _, exists := groups[groupEnd]; !exists {
			groupKeys = append(groupKeys, groupEnd)
		}
		groups[groupEnd] = append(groups[groupEnd], bar)
	}
	sort.Strings(groupKeys)
	m.HourGroups = make([]hourGroup, 0, len(groupKeys))
	for _, gk := range groupKeys {
		m.HourGroups = append(m.HourGroups, hourGroup{periodEnd: gk, bars: groups[gk]})
	}
	m.Frames[Degree1H] = hourlyBars
	m.HourPrices = hourPrices

	if len(used) > 0 {
		cov := &HourlyCoverage{
			FirstDate: used[0].Format("2006-01-02"),
			LastDate:  used[len(used)-1].Format("2006-01-02"),
		}
		minHour, maxHour := 24, -1
		sourceSet := map[string]bool{}
		for i, t := range used {
			h := t.Hour()
			if h >= 4 && h < 20 {
				if h < minHour {
					minHour = h
				}
				if h+1 > maxHour {
					maxHour = h + 1
				}
			} else {
				cov.Overnight = true
				src := hourlyBars[i].Source
				if src == "" {
					src = "market"
				}
				sourceSet[src] = true
			}
		}
		if maxHour >= 0 {
			cov.DayStart = fmt.Sprintf("%02d:00", minHour)
			cov.DayEnd = fmt.Sprintf("%02d:00", maxHour)
		}
		for s := range sourceSet {
			cov.Sources = append(cov.Sources, s)
		}
		sort.Strings(cov.Sources)
		m.HourlyCoverage = cov
	}
}

func (m *MarketBars) loadRegularHours(hourly []RawBar, defaultObserved, explicitHourlyObs time.Time) {
	obsAt := defaultObserved
	if !explicitHourlyObs.IsZero() {
		obsAt = explicitHourlyObs.UTC()
	}
	observed := obsAt
	if m.AsOf.Before(obsAt) {
		observed = m.AsOf
	}
	firstDay := time.UnixMilli(hourly[0].Time).In(m.Cal.Loc).AddDate(0, 0, -1).Format("2006-01-02")
	lastDay := observed.In(m.Cal.Loc).AddDate(0, 0, 1).Format("2006-01-02")

	rows := make(map[int64]RawBar, len(hourly))
	for _, b := range hourly {
		rows[b.Time] = b
	}

	var hourlyBars []Bar
	var hourPrices []PriceBar
	for _, w := range m.Sessions {
		if w.Date < firstDay || w.Date > lastDay {
			continue
		}
		slots := SessionSlots(w)
		for i := 0; i < len(slots); i += 4 {
			endIdx := min(i+4, len(slots))
			group := slots[i:endIdx]
			if len(group) == 0 || !group[0].start.Before(observed) {
				continue
			}
			var expected []slotPair
			for _, s := range group {
				if s.start.Before(observed) && (!s.end.After(observed) || !m.AsOf.Before(obsAt)) {
					expected = append(expected, s)
				}
			}
			var bars []Bar
			for _, s := range expected {
				b, ok := rows[s.start.UnixMilli()]
				if !ok {
					continue
				}
				label := UTCLabel(s.end)
				bar := Bar{
					Time:      s.start.UnixMilli(),
					CloseTime: s.end.UnixMilli(),
					Label:     label,
					PeriodEnd: label,
					Open:      b.Open,
					High:      b.High,
					Low:       b.Low,
					Close:     b.Close,
					Volume:    b.Volume,
					HighOn:    label,
					LowOn:     label,
					HighTime:  b.Time,
					LowTime:   b.Time,
					IsForming: s.end.After(observed),
					Session:   b.Session,
					Source:    b.Source,
				}
				bars = append(bars, bar)
				hourPrices = append(hourPrices, PriceBar{
					Time: label, TimeMs: s.end.UnixMilli(), Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume,
				})
			}
			hourlyBars = append(hourlyBars, bars...)
			if len(bars) > 0 && len(bars) == len(expected) {
				m.HourGroups = append(m.HourGroups, hourGroup{periodEnd: UTCLabel(group[len(group)-1].end), bars: bars})
			} else if len(expected) > 0 {
				m.OmittedPeriods["4H:"+UTCLabel(group[len(group)-1].end)] = true
			}
		}
	}
	m.Frames[Degree1H] = hourlyBars
	m.HourPrices = hourPrices
}

// SampleFourHours aggregates 1H groups into 4H bars within optional (start, end] bounds.
func (m *MarketBars) SampleFourHours(start, end string, after bool) []Bar {
	var out []Bar
	for _, hg := range m.HourGroups {
		if (start != "" && hg.periodEnd < start) || (end != "" && hg.bars[0].Label > end) {
			continue
		}
		var group []Bar
		if start != "" || end != "" {
			for _, b := range hg.bars {
				if start != "" && (b.Label < start || (after && b.Label == start)) {
					continue
				}
				if end != "" && b.Label > end {
					continue
				}
				group = append(group, b)
			}
		} else {
			group = hg.bars
		}
		if len(group) == 0 {
			continue
		}
		highBar, lowBar := group[0], group[0]
		vol := 0.0
		srcSet := make(map[string]bool, 2)
		for _, b := range group {
			if b.High > highBar.High {
				highBar = b
			}
			if b.Low < lowBar.Low {
				lowBar = b
			}
			vol += b.Volume
			if b.Source != "" {
				srcSet[b.Source] = true
			}
		}
		var forming bool
		if m.Extended {
			peTime, err := time.Parse(time.RFC3339, hg.periodEnd)
			forming = (err == nil && peTime.After(m.HourlyObserved)) || (end != "" && end < hg.periodEnd)
		} else {
			lastB := group[len(group)-1]
			forming = lastB.IsForming || lastB.Label != hg.periodEnd
		}
		src := ""
		if len(srcSet) == 1 {
			for k := range srcSet {
				src = k
			}
		} else if len(srcSet) > 1 {
			src = "mixed"
		}
		peMs := group[len(group)-1].CloseTime
		if peTime, err := time.Parse(time.RFC3339, hg.periodEnd); err == nil {
			peMs = peTime.UnixMilli()
		}
		out = append(out, Bar{
			Time:      group[0].Time,
			CloseTime: peMs,
			Label:     hg.periodEnd,
			PeriodEnd: hg.periodEnd,
			Open:      group[0].Open,
			High:      highBar.High,
			Low:       lowBar.Low,
			Close:     group[len(group)-1].Close,
			Volume:    vol,
			HighOn:    highBar.HighOn,
			LowOn:     lowBar.LowOn,
			HighTime:  highBar.HighTime,
			LowTime:   lowBar.LowTime,
			IsForming: forming,
			Source:    src,
		})
	}
	return out
}

// SessionClose converts a daily YYYY-MM-DD label to its scheduled UTC session close timestamp.
func (m *MarketBars) SessionClose(label string) string {
	if len(label) > 10 {
		return label
	}
	if w, ok := m.SessionByDate[label]; ok {
		return UTCLabel(w.Close)
	}
	return label
}

// HourAnchor maps a daily swing anchor to the exact intraday 1H bar timestamp matching price,
// falling back to SessionClose when adjustments differ or intraday provenance is ambiguous.
func (m *MarketBars) HourAnchor(label string, price float64, kind int) string {
	if len(label) > 10 {
		return label
	}
	end := m.SessionClose(label)
	var firstCleanEnd string
	if m.Extended {
		if w, ok := m.SessionByDate[label]; ok {
			firstCleanEnd = UTCLabel(w.Open.Truncate(time.Hour).Add(2 * time.Hour))
			if w.Open.Minute() == 0 && w.Open.Second() == 0 {
				firstCleanEnd = UTCLabel(w.Open.Add(time.Hour))
			}
		}
	}

	bestMatch := ""
	bestVal := 0.0
	for _, hp := range m.HourPrices {
		if hp.Time < label || hp.Time > end {
			continue
		}
		if firstCleanEnd != "" && hp.Time < firstCleanEnd {
			continue
		}
		cand := hp.Low
		if kind > 0 {
			cand = hp.High
		}
		if bestMatch == "" || (kind > 0 && cand > bestVal) || (kind <= 0 && cand < bestVal) {
			bestMatch = hp.Time
			bestVal = cand
		}
	}
	if bestMatch != "" {
		tol := max(0.02, math.Abs(price)*0.00005)
		if math.Abs(bestVal-price) <= tol {
			return bestMatch
		}
	}
	return end
}

// Sample resamples daily bars into level ("3M", "1M", "1W", "1D") within optional [start, end].
func (m *MarketBars) Sample(level Degree, start, end string) []Bar {
	var data []dailyRow
	for _, r := range m.Daily {
		if start != "" && r.date < start {
			continue
		}
		if end != "" && r.date > end {
			continue
		}
		data = append(data, r)
	}
	if level == Degree1D {
		out := make([]Bar, len(data))
		for i, r := range data {
			closeMs := r.bar.CloseTime
			if w, ok := m.SessionByDate[r.date]; ok {
				closeMs = w.Close.UnixMilli()
			} else if closeMs == 0 {
				closeMs = r.bar.Time + 86_400_000
			}
			out[i] = Bar{
				Time:      r.bar.Time,
				CloseTime: closeMs,
				Label:     r.date,
				PeriodEnd: r.date,
				Open:      r.bar.Open,
				High:      r.bar.High,
				Low:       r.bar.Low,
				Close:     r.bar.Close,
				Volume:    r.bar.Volume,
				HighOn:    r.date,
				LowOn:     r.date,
				HighTime:  r.bar.Time,
				LowTime:   r.bar.Time,
				IsForming: m.FinalClosedSession == "" || r.date > m.FinalClosedSession,
				Session:   r.bar.Session,
				Source:    r.bar.Source,
			}
		}
		return out
	}
	if len(data) == 0 {
		return nil
	}

	type bucket struct {
		endpoint string
		rows     []dailyRow
	}
	var buckets []bucket
	for _, r := range data {
		ep := periodBucketEndpoint(r.day, level)
		if len(buckets) == 0 || buckets[len(buckets)-1].endpoint != ep {
			buckets = append(buckets, bucket{endpoint: ep, rows: []dailyRow{r}})
		} else {
			buckets[len(buckets)-1].rows = append(buckets[len(buckets)-1].rows, r)
		}
	}

	lastDataDate := data[len(data)-1].date
	ends := m.periodEnds[level]
	out := make([]Bar, 0, len(buckets))

	for _, b := range buckets {
		first := b.rows[0].date
		last := b.rows[len(b.rows)-1].date
		scheduled := ends[b.endpoint]
		if scheduled == "" {
			scheduled = b.endpoint
		}
		incomplete := last < scheduled || (m.FinalClosedSession == "" || scheduled > m.FinalClosedSession)
		if last < scheduled && m.FinalClosedSession != "" && scheduled <= m.FinalClosedSession && last < lastDataDate {
			if m.Cal.Name == "XNYS" || m.Cal.Name == "24/7" || m.StrictCalendar {
				m.OmittedPeriods[string(level)+":"+b.endpoint] = true
				continue
			}
		}
		// Gap check between first and last observed session inside the bucket.
		if m.Cal.Name == "XNYS" || m.Cal.Name == "24/7" || m.StrictCalendar {
			expCount := m.countSessionsBetween(first, last)
			if expCount != len(b.rows) {
				m.OmittedPeriods[string(level)+":"+b.endpoint] = true
				continue
			}
		}

		highRow, lowRow := b.rows[0], b.rows[0]
		vol := 0.0
		for _, r := range b.rows {
			if r.bar.High > highRow.bar.High {
				highRow = r
			}
			if r.bar.Low < lowRow.bar.Low {
				lowRow = r
			}
			vol += r.bar.Volume
		}
		closeMs := b.rows[len(b.rows)-1].bar.CloseTime
		if w, ok := m.SessionByDate[last]; ok {
			closeMs = w.Close.UnixMilli()
		}
		out = append(out, Bar{
			Time:      b.rows[0].bar.Time,
			CloseTime: closeMs,
			Label:     last,
			PeriodEnd: b.endpoint,
			Open:      b.rows[0].bar.Open,
			High:      highRow.bar.High,
			Low:       lowRow.bar.Low,
			Close:     b.rows[len(b.rows)-1].bar.Close,
			Volume:    vol,
			HighOn:    highRow.date,
			LowOn:     lowRow.date,
			HighTime:  highRow.bar.Time,
			LowTime:   lowRow.bar.Time,
			IsForming: incomplete,
		})
	}
	return out
}

func (m *MarketBars) countSessionsBetween(first, last string) int {
	i0 := sort.Search(len(m.Sessions), func(i int) bool { return m.Sessions[i].Date >= first })
	i1 := sort.Search(len(m.Sessions), func(i int) bool { return m.Sessions[i].Date > last })
	return max(0, i1-i0)
}

// SampleAfter returns bars strictly after start (and <= end if non-empty).
func (m *MarketBars) SampleAfter(level Degree, start, end string) []Bar {
	if level == Degree4H {
		return m.SampleFourHours(start, end, true)
	}
	if level == Degree1H {
		var out []Bar
		for _, b := range m.Frames[Degree1H] {
			if b.Label > start && (end == "" || b.Label <= end) {
				out = append(out, b)
			}
		}
		return out
	}
	idx := sort.Search(len(m.Daily), func(i int) bool { return m.Daily[i].date > start })
	if idx >= len(m.Daily) {
		return nil
	}
	return m.Sample(level, m.Daily[idx].date, end)
}

// FirstHourDay returns the YYYY-MM-DD of the earliest loaded hourly bar, if any.
func (m *MarketBars) FirstHourDay() (string, bool) {
	if len(m.HourPrices) == 0 || len(m.HourPrices[0].Time) < 10 {
		return "", false
	}
	return m.HourPrices[0].Time[:10], true
}

// PriceSlice returns observed bars strictly after start (and <= end if non-empty),
// mirroring WaveDesk MarketBars.price_slice for causal validation and excursion measurements.
func (m *MarketBars) PriceSlice(level Degree, start, end string, closedOnly bool) []PriceBar {
	if !level.IsHourly() {
		lo := sort.Search(len(m.Daily), func(i int) bool { return m.Daily[i].date >= start })
		if lo >= len(m.Daily) || (end != "" && m.Daily[lo].date > end) {
			return nil
		}
		lo++ // Python price_slice: subset.iloc[1:]
		hi := len(m.Daily)
		if end != "" {
			hi = lo + sort.Search(len(m.Daily)-lo, func(i int) bool { return m.Daily[lo+i].date > end })
		}
		if closedOnly && m.FinalClosedSession != "" && hi > lo {
			cutoff := lo + sort.Search(hi-lo, func(i int) bool { return m.Daily[lo+i].date > m.FinalClosedSession })
			if cutoff < hi {
				hi = cutoff
			}
		}
		if lo >= hi {
			return nil
		}
		out := make([]PriceBar, 0, hi-lo)
		for _, r := range m.Daily[lo:hi] {
			out = append(out, PriceBar{
				Time: r.date, TimeMs: r.bar.Time, Open: r.bar.Open, High: r.bar.High, Low: r.bar.Low, Close: r.bar.Close, Volume: r.bar.Volume,
			})
		}
		return out
	}

	start = m.SessionClose(start)
	latest := ""
	frames := m.Frames[level]
	for i := len(frames) - 1; i >= 0; i-- {
		if !closedOnly || !frames[i].IsForming {
			latest = frames[i].Label
			break
		}
	}
	if latest == "" {
		return nil
	}
	if end == "" || latest < end {
		end = latest
	}
	lo := sort.Search(len(m.HourPrices), func(i int) bool { return m.HourPrices[i].Time > start })
	hi := lo + sort.Search(len(m.HourPrices)-lo, func(i int) bool { return m.HourPrices[lo+i].Time > end })
	if lo >= hi {
		return nil
	}
	return m.HourPrices[lo:hi:hi]
}

// FutureDates computes count future trading timestamps after lastBar using the exchange calendar.
func (m *MarketBars) FutureDates(level Degree, lastBar Bar, count int) []string {
	if count <= 0 {
		count = 12
	}
	projSessions := m.futureSessions
	if len(projSessions) == 0 {
		projSessions = m.Sessions
	}
	if level.IsHourly() {
		lastT, err := time.Parse(time.RFC3339, lastBar.PeriodEnd)
		if err != nil {
			lastT = time.UnixMilli(lastBar.CloseTime).UTC()
		}
		day := lastT.In(m.Cal.Loc).Format("2006-01-02")
		var future []string

		if m.Extended {
			if m.Cal.Name != "XNYS" {
				step := 1
				if level == Degree4H {
					step = 4
				}
				i0 := sort.Search(len(projSessions), func(i int) bool { return projSessions[i].Date >= day })
				for idx := i0; idx < len(projSessions) && idx < i0+20; idx++ {
					d, _ := parseDateUTC(projSessions[idx].Date)
					base := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, m.Cal.Loc)
					for hour := step; hour <= 24; hour += step {
						end := base.Add(time.Duration(hour) * time.Hour).UTC()
						lbl := UTCLabel(end)
						if end.After(lastT) && (len(future) == 0 || future[len(future)-1] != lbl) {
							future = append(future, lbl)
						}
						if len(future) >= count {
							return future
						}
					}
				}
				return future
			}
			// US extended session futures slots (matching 04:00-20:00 or overnight 24/5 when present).
			if m.HourlyCoverage != nil && m.HourlyCoverage.Overnight {
				step := 1
				if level == Degree4H {
					step = 4
				}
				startD, _ := parseDateUTC(day)
				for off := 0; off < 14; off++ {
					d := startD.AddDate(0, 0, off)
					base := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, m.Cal.Loc)
					for hour := step; hour <= 24; hour += step {
						st := base.Add(time.Duration(hour-1) * time.Hour)
						wd, h := st.Weekday(), st.Hour()
						if st.Before(us235StartNY) {
							if wd == time.Saturday || (wd == time.Sunday && h < 18) || (wd == time.Friday && h >= 17) {
								continue
							}
						} else {
							if wd == time.Saturday {
								continue
							}
							if level == Degree1H {
								if h == 20 || (wd == time.Sunday && h < 21) || (wd == time.Friday && h >= 20) {
									continue
								}
							} else {
								if (wd == time.Sunday && h < 20) || (wd == time.Friday && h >= 20) {
									continue
								}
							}
							dayRef := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, m.Cal.Loc)
							if (level == Degree1H && h >= 21) || (level == Degree4H && h >= 20) {
								dayRef = dayRef.AddDate(0, 0, 1)
							}
							if _, open := m.Cal.projectedSessionWindowFor(dayRef); !open {
								continue
							}
						}
						end := base.Add(time.Duration(hour) * time.Hour).UTC()
						if end.After(lastT) {
							future = append(future, UTCLabel(end))
						}
						if len(future) >= count {
							return future
						}
					}
				}
				return future
			}
			i0 := sort.Search(len(projSessions), func(i int) bool { return projSessions[i].Date >= day })
			for idx := i0; idx < len(projSessions); idx++ {
				w := projSessions[idx]
				d, _ := parseDateUTC(w.Date)
				base := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, m.Cal.Loc)
				endHour := min(20, w.Close.In(m.Cal.Loc).Hour()+4)
				if level == Degree1H {
					for h := 5; h <= endHour; h++ {
						end := base.Add(time.Duration(h) * time.Hour).UTC()
						if end.After(lastT) {
							future = append(future, UTCLabel(end))
						}
					}
				} else {
					limit := ((endHour + 3) / 4) * 4
					for h := 8; h <= limit; h += 4 {
						end := base.Add(time.Duration(h) * time.Hour).UTC()
						if end.After(lastT) {
							future = append(future, UTCLabel(end))
						}
					}
				}
				if len(future) >= count {
					return future[:count]
				}
			}
			return future
		}

		i0 := sort.Search(len(projSessions), func(i int) bool { return projSessions[i].Date >= day })
		for idx := i0; idx < len(projSessions); idx++ {
			slots := SessionSlots(projSessions[idx])
			if level == Degree1H {
				for _, s := range slots {
					if s.end.After(lastT) {
						future = append(future, UTCLabel(s.end))
					}
				}
			} else {
				for j := 0; j < len(slots); j += 4 {
					end := slots[min(j+4, len(slots))-1].end
					if end.After(lastT) {
						future = append(future, UTCLabel(end))
					}
				}
			}
			if len(future) >= count {
				return future[:count]
			}
		}
		return future
	}

	i0 := sort.Search(len(projSessions), func(i int) bool { return projSessions[i].Date > lastBar.PeriodEnd })
	if level == Degree1D {
		var future []string
		for idx := i0; idx < len(projSessions) && len(future) < count; idx++ {
			future = append(future, projSessions[idx].Date)
		}
		return future
	}
	var future []string
	var lastEP string
	for idx := i0; idx < len(projSessions); idx++ {
		w := projSessions[idx]
		d, _ := parseDateUTC(w.Date)
		ep := periodBucketEndpoint(d, level)
		if ep != lastEP {
			if len(future) >= count {
				break
			}
			future = append(future, w.Date)
			lastEP = ep
		} else if len(future) > 0 {
			future[len(future)-1] = w.Date
		}
	}
	if len(future) > count {
		future = future[:count]
	}
	return future
}

// ParseLabelMs parses a MarketBars Label (YYYY-MM-DD or RFC3339) into Unix milliseconds.
func ParseLabelMs(label string, loc *time.Location) int64 {
	if len(label) == 10 {
		if loc == nil {
			loc = time.UTC
		}
		if t, err := time.ParseInLocation("2006-01-02", label, loc); err == nil {
			return t.UnixMilli()
		}
	}
	if t, err := time.Parse(time.RFC3339, label); err == nil {
		return t.UnixMilli()
	}
	return 0
}

// DisplayTime maps date onto the nearest chart bar timestamp >= date (clamped to last bar).
func DisplayTime(times []string, date string) string {
	if len(times) == 0 {
		return date
	}
	idx := sort.Search(len(times), func(i int) bool { return times[i] >= date })
	if idx >= len(times) {
		idx = len(times) - 1
	}
	return times[idx]
}

// AddMonthsOrYears returns YYYY-MM-DD shifted by (years, months, days) matching pandas DateOffset.
func AddDateLabel(label string, years, months, days int) string {
	base := label
	if len(base) > 10 {
		base = base[:10]
	}
	t, err := parseDateUTC(base)
	if err != nil {
		return label
	}
	return t.AddDate(years, months, days).Format("2006-01-02")
}

// StrToInt helper retained for clean parsing without exposing strconv leaks.
func parseIntSafe(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
