# Authoritative Exchange Calendars & Session Semantics Report (`CALENDAR_REPORT.md`)

**Calendar Version**: `openbar-calendar-v4-authoritative` · **Algorithm Version**: `wave-v5-unified-causal` · **Commit**: `9ae3d38`

## 1. Baseline Issues Resolved (R04 & R07)

1. **Silent `XNYS` Fallback Removed (`R07`)**: Unknown exchange prefixes (`LSE:VOD`, `TSE:7203`, `CFE:VX1!`, `UNKNOWN`, empty names) now map explicitly to `"UNSUPPORTED"` in `LookupCalendar` / `CalendarForSymbol` and fail closed with `ErrUnsupportedCalendar` instead of silently inheriting New York hours and holidays.
2. **Bundled Authoritative Offline Holiday & Half-Day Datasets (`work/wave/calendar_data.go`)**:
   - **`XNYS` (`1998-01-01` .. `2027-12-31`)**: Full statutory federal/exchange holidays including special closures (e.g., `2025-01-09` President Jimmy Carter National Day of Mourning) and scheduled `13:00 ET` early closes (`day before Independence Day`, `Black Friday`, `Christmas Eve`).
   - **`XSHG` / `XSHE` (`2020-01-01` .. `2026-12-31`)**: Official SSE/SZSE annual holiday closures (including extended 2020 Spring Festival through Jan 31); mainland weekend makeup workdays (调休补班) never falsely become exchange trading days.
   - **`XHKG` (`2020-01-01` .. `2026-12-31`)**: Official HKEX statutory holidays, half-day `12:00 HKT` sessions (Christmas Eve / New Year's Eve / Lunar New Year's Eve), and pre-SWT full-day severe weather closures (severe weather trading active from `2024-09-23`).
   - **`24/7`**: Continuous UTC calendar for cryptocurrency instruments.
3. **Out-of-Coverage Fail-Closed Policy**:
   - `CalendarSpec.SessionStatus(date)` distinguishes `open`, `half_day`, `closed_holiday`, `closed_weekend`, `out_of_coverage`, and `unsupported`.
   - Historical bars outside coverage return `ErrCalendarOutOfCoverage` / omit invalid sessions cleanly; forward-only `projectedSessionWindowFor` generates future scenario X-axis dates beyond `CoverageEnd` without relaxing historical session validation.

## 2. Unified Intraday & Multi-Session Close Time Semantics (`R04`)

- **`ResolveBarCloseTimeForSession(calName, session, interval, open)`**: Shared single source of truth called by `NewMarketBars`, `marketBarsToWaveRawForSession`, `waveLocalFallback`, and `work/pine/wave.go`.
- **US ETH & Overnight (`XNYS`)**: Supports `04:00–20:00 ET` (or `17:00 ET` on half-days) and cross-midnight overnight sessions (`20:00–04:00 ET`), mapping `20:00–23:59 ET` bars to the `T+1` open session day and rejecting bars whose `T+1` session is a market holiday.
- **CN / HK Lunch Break Clipping**: Morning session intraday intervals clip to `BreakStart` (`11:30 CST` for CN, `12:00 HKT` for HK); half-day HKEX sessions close cleanly at `12:00 HKT`.
- **UTC-Midnight Daily Stamps & DST**: `calendarDateForOpen` preserves calendar dates on `Time % 86_400_000 == 0` while resolving exact closing bells in `cal.Loc` across Spring/Fall DST transitions.
- **Unresolved Close Fail-Closed**: Historical hourly bars lacking `CloseTime` whose close time cannot be verified via `ResolveBarCloseTimeForSession` are rejected before `NormalizeBars`.

## 3. Verification

- `work/wave/calendar_test.go`: All 10 R07 tests + calendar session, holiday, half-day, pre-SWT weather, out-of-coverage, and ETH overnight tests pass under `go test -race -count=1 ./wave`.
- `work/wave_time_semantics_test.go` & `work/pine/wave_test.go`: All R04 replay `ObservedAt`, DST, early-close, CN/HK break, and weekly/monthly native-degree preservation tests pass under `-race`.
