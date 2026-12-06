package wave

// CalendarVersion must change whenever supported calendar rules, holiday datasets, or coverage change.
const CalendarVersion = "openbar-calendar-v4-authoritative"

// CalendarSessionStatus describes whether an exchange date is open, half-day,
// closed, outside bundled calendar coverage, or unsupported.
type CalendarSessionStatus string

const (
	SessionOpen          CalendarSessionStatus = "open"
	SessionHalfDay       CalendarSessionStatus = "half_day"
	SessionClosedHoliday CalendarSessionStatus = "closed_holiday"
	SessionClosedWeekend CalendarSessionStatus = "closed_weekend"
	SessionOutOfCoverage CalendarSessionStatus = "out_of_coverage"
	SessionUnsupported   CalendarSessionStatus = "unsupported"
)

const (
	xnysCoverageStart = "1998-01-01"
	xnysCoverageEnd   = "2027-12-31"
	cnHkCoverageStart = "2020-01-01"
	cnHkCoverageEnd   = "2026-12-31"
	calendarUpdatedAt = "2026-12-07"
)

// Authoritative offline China A-share (SSE / SZSE) weekday holiday closures (2020-2026).
// Source: SSE/SZSE annual official holiday notices (关于部分节假日休市安排的通知).
// Note: Mainland weekend makeup workdays (调休补班) are never exchange trading days.
var cnEquityHolidays = map[int]bool{
	// 2020 (Spring Festival extended through Jan 31 due to COVID-19; resumed Feb 3)
	20200101: true,
	20200124: true, 20200127: true, 20200128: true, 20200129: true, 20200130: true, 20200131: true,
	20200406: true,
	20200501: true, 20200504: true, 20200505: true,
	20200625: true, 20200626: true,
	20201001: true, 20201002: true, 20201005: true, 20201006: true, 20201007: true, 20201008: true,

	// 2021
	20210101: true,
	20210211: true, 20210212: true, 20210215: true, 20210216: true, 20210217: true,
	20210405: true,
	20210503: true, 20210504: true, 20210505: true,
	20210614: true,
	20210920: true, 20210921: true,
	20211001: true, 20211004: true, 20211005: true, 20211006: true, 20211007: true,

	// 2022
	20220103: true,
	20220131: true, 20220201: true, 20220202: true, 20220203: true, 20220204: true,
	20220404: true, 20220405: true,
	20220502: true, 20220503: true, 20220504: true,
	20220603: true,
	20220912: true,
	20221003: true, 20221004: true, 20221005: true, 20221006: true, 20221007: true,

	// 2023
	20230102: true,
	20230123: true, 20230124: true, 20230125: true, 20230126: true, 20230127: true,
	20230405: true,
	20230501: true, 20230502: true, 20230503: true,
	20230622: true, 20230623: true,
	20230929: true, 20231002: true, 20231003: true, 20231004: true, 20231005: true, 20231006: true,

	// 2024
	20240101: true,
	20240209: true, 20240212: true, 20240213: true, 20240214: true, 20240215: true, 20240216: true,
	20240404: true, 20240405: true,
	20240501: true, 20240502: true, 20240503: true,
	20240610: true,
	20240916: true, 20240917: true,
	20241001: true, 20241002: true, 20241003: true, 20241004: true, 20241007: true,

	// 2025
	20250101: true,
	20250128: true, 20250129: true, 20250130: true, 20250131: true, 20250203: true, 20250204: true,
	20250404: true,
	20250501: true, 20250502: true, 20250505: true,
	20250602: true,
	20251001: true, 20251002: true, 20251003: true, 20251006: true, 20251007: true, 20251008: true,

	// 2026
	20260101: true, 20260102: true,
	20260216: true, 20260217: true, 20260218: true, 20260219: true, 20260220: true, 20260223: true,
	20260406: true,
	20260501: true, 20260504: true, 20260505: true,
	20260619: true,
	20260925: true,
	20261001: true, 20261002: true, 20261005: true, 20261006: true, 20261007: true,
}

// Authoritative offline HKEX full-day weekday closures (2020-2026),
// including statutory public holidays and pre-SWT full-day severe-weather suspensions.
// Source: HKEX holiday circulars and weather suspension notices (SWT active since 2024-09-23).
var hkexHolidays = map[int]bool{
	// 2020
	20200101: true, 20200127: true, 20200128: true, 20200410: true, 20200413: true,
	20200430: true, 20200501: true, 20200625: true, 20200701: true, 20201001: true,
	20201002: true, 20201026: true, 20201225: true,

	// 2021
	20210101: true, 20210212: true, 20210215: true, 20210402: true, 20210405: true,
	20210406: true, 20210519: true, 20210614: true, 20210701: true, 20210922: true,
	20211001: true, 20211014: true, 20211227: true,

	// 2022
	20220201: true, 20220202: true, 20220203: true, 20220405: true, 20220415: true,
	20220418: true, 20220502: true, 20220509: true, 20220603: true, 20220701: true,
	20220912: true, 20221004: true, 20221226: true, 20221227: true,

	// 2023 (includes Typhoon Talim 07-17, Typhoon Saola 09-01, Black Rainstorm 09-08)
	20230102: true, 20230123: true, 20230124: true, 20230125: true, 20230405: true,
	20230407: true, 20230410: true, 20230501: true, 20230526: true, 20230622: true,
	20230717: true, 20230901: true, 20230908: true, 20231002: true, 20231023: true,
	20231225: true, 20231226: true,

	// 2024 (includes Super Typhoon Yagi 09-06; SWT effective 2024-09-23)
	20240101: true, 20240212: true, 20240213: true, 20240329: true, 20240401: true,
	20240404: true, 20240501: true, 20240515: true, 20240610: true, 20240701: true,
	20240906: true, 20240918: true, 20241001: true, 20241011: true, 20241225: true,
	20241226: true,

	// 2025
	20250101: true, 20250129: true, 20250130: true, 20250131: true, 20250404: true,
	20250418: true, 20250421: true, 20250501: true, 20250505: true, 20250701: true,
	20251001: true, 20251007: true, 20251029: true, 20251225: true, 20251226: true,

	// 2026
	20260101: true, 20260217: true, 20260218: true, 20260219: true, 20260403: true,
	20260406: true, 20260407: true, 20260501: true, 20260525: true, 20260619: true,
	20260701: true, 20261001: true, 20261019: true, 20261225: true,
}

// HKEX half-day trading eves (morning session only 09:30-12:00 HKT, no afternoon session).
var hkexHalfDays = map[int]bool{
	20200124: true, 20201224: true, 20201231: true,
	20210211: true, 20211224: true, 20211231: true,
	20220131: true,
	// 2023 had no weekday eves.
	20240209: true, 20241224: true, 20241231: true,
	20250128: true, 20251224: true, 20251231: true,
	20260216: true, 20261224: true, 20261231: true,
}
