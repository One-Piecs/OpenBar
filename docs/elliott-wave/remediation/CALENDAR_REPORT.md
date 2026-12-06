# Calendar and Time Semantics Report

## R04 time semantics

Before the change, `marketBarsToWaveRaw` used `open + intervalMilliseconds`. A 15:30 ET hourly bar therefore closed at 16:30, daily bars stamped at UTC midnight ended 24 hours later, and DST did not adjust the inferred close. The deterministic reproducer is `go test -count=1 . -run '^TestWaveCalendarAwareRawCloseTimes$'` in `work/`; pre-fix output failed regular-close, spring-DST, autumn-DST, and UTC-midnight daily cases.

Native fallback, fetched bars, and Pine each inferred close times separately. Replay also replaced feed observation time with the replay cutoff and accepted a missing close timestamp as if the bar were available at its open. The shared `wave.ResolveBarCloseTime` now uses OpenBar's existing calendar/session model. Native conversion and Pine receive calendar and interval identity; replay preserves the actual fetch observation time and filters by bar close. Weekly and monthly chart bars no longer pass through the daily MTF adapter.

`TestWaveCalendarAwareRawCloseTimes` covers normal and early US closes, DST transition dates, and daily UTC-midnight stamps. `TestResolveBarCloseTimeSessionAndCalendarBoundaries` covers China/Hong Kong lunch sessions, a holiday-shortened US week, leap-year month end, and 24/7 day/week boundaries. An after-hours regular-session bar is rejected. Full repository tests passed after these changes.

R04 is **PARTIAL** because current calendar holiday rules and point-in-time data metadata do not prove every market's actual bar availability.

## R07 calendar coverage

Source tracing showed that unknown prefixed markets fell through to XNYS. `TestWaveUnsupportedMarketCalendarFailsClosed` covers CME, CFFEX, FX, TSE, and TVC symbols. The calendar lookup now returns no session for unsupported exchanges, and cache/research versions are `openbar-calendar-v3` and `wave-v4-calendar-fail-closed`.

R07 remains **PARTIAL**: XSHG/XSHE and XHKG holiday formulas remain simplified and lack official versioned schedules, coverage ranges, one-off exchange closures, and all half-day rules. XNYS rules also remain code-derived rather than sourced from a bundled authoritative calendar. US ETH/futures overnight variants are not modeled by the regular-session resolver. Do not infer calendar support for those cases from the passing boundary tests.
