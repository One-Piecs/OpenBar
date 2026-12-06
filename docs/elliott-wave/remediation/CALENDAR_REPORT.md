# Calendar and Time Semantics Report

## Reproduction

Before the change, `marketBarsToWaveRaw` used `open + intervalMilliseconds`. A 15:30 ET hourly bar therefore closed at 16:30, daily bars stamped at UTC midnight ended 24 hours later, and DST did not adjust the inferred close. The deterministic reproducer is `go test -count=1 . -run '^TestWaveCalendarAwareRawCloseTimes$'` in `work/`; the pre-fix output failed regular-close, spring-DST, autumn-DST, and UTC-midnight daily cases.

## Root cause and change

Native fallback, fetched bars, and Pine each inferred close times separately. Replay also replaced feed observation time with the replay cutoff and accepted a missing close timestamp as if the bar were available at its open. The shared `wave.ResolveBarCloseTime` now uses OpenBar's existing calendar/session model. Native conversion and Pine receive calendar and interval identity; replay preserves the actual fetch observation time and filters by bar close. Weekly and monthly chart bars no longer pass through the daily MTF adapter.

## Verification

`TestWaveCalendarAwareRawCloseTimes` covers normal and early US closes, DST transition dates, and daily UTC-midnight stamps. `TestResolveBarCloseTimeSessionAndCalendarBoundaries` covers China/Hong Kong lunch sessions, a holiday-shortened US week, leap-year month end, and 24/7 day/week boundaries. An after-hours regular-session bar is rejected. `TestWaveLocalFallbackPreservesWeeklyAndMonthlyInputGranularity` verifies weekly/monthly input does not select the daily adapter.

Current focused run: 71 tests passed across wave/Pine/root selection. Current full repository run: 772 tests passed across 9 packages.

## Limits and status

R04 is **PARTIAL**. The resolver shares existing calendar rules but does not make those rules authoritative or complete. XSHG/XSHE and XHKG holiday schedules, historical ad hoc closures, US ETH/futures overnight sessions, feed-native `AvailableAt`, and point-in-time adjustment history are not established by these tests. See `DATA_SEMANTICS.md` and `KNOWN_LIMITATIONS.md` when added. R07 remains open. The result is insufficient to claim reliable historical availability for every supported market.
