# Wave Data Time Semantics

## Contract implemented in this stage

- `BarOpenTime` is the upstream bar timestamp (`RawBar.Time`).
- `BarCloseTime` is the calendar-derived earliest completion time for the interval. `wave.ResolveBarCloseTime` returns failure when the supported session model cannot establish it.
- `ObservedAt` remains the wall-clock time at which the feed snapshot was obtained. Replay no longer rewrites it to the simulated `AsOf`.
- `AvailableAt` and pivot `ConfirmedAt` remain derived by the engine from completed source bars; a forming parent bar is not eligible to influence a child state.
- `AsOf` is the simulated analysis cutoff. Replay includes only rows whose resolved close is at or before that cutoff.
- `TradingDate` is currently resolved through the existing `CalendarSpec` session mapping.

Native chart conversion, wave feed conversion, and Pine wave conversion call the same calendar close resolver. The resolver handles 24/7 fixed intervals, XNYS regular sessions and early closes represented by the existing calendar, XSHG/XSHE and XHKG lunch breaks, and daily/weekly/monthly/quarter endpoints. Calendar and algorithm versions are `openbar-calendar-v3` and `wave-v4-calendar-fail-closed` so cached results and research records do not mix old timing behavior with the new contract and unsupported-market handling.

## Fail-closed behavior

Rows with no resolved close time are not admitted by the local fallback or replay cutoff. Pine marks the corresponding source row invalid when the caller provides OpenBar calendar context. This prevents an unknown timestamp from being substituted with its open time.

## Limits

This is not a complete point-in-time market calendar. XSHG/XSHE and XHKG holidays remain simplified, XNYS holiday logic has finite modeled rules, and the current resolver does not model all US premarket/postmarket or futures overnight session variants. Provider-specific observed/available timestamps and point-in-time corporate-action adjustment history are not available in the current feed contract. These gaps remain open under R04/R07 and prohibit treating every market/session combination as verified.

Historical data fetched today can reproduce prices but cannot prove what was observable at the historical instant unless the provider supplies point-in-time availability metadata. Replay must be interpreted within that limitation.
