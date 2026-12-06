# Data Semantics, Calendars, & Zero-Lookahead Guarantees

This document specifies all market calendar, session boundary, adjustment, and causal timestamp invariants enforced across `work/wave/` and `work/wave_*.go`.

## 1. Explicit Causal Time Model

Every structural object separates the physical price extreme time from the confirmation/availability time:

| Field | Semantics | Usage |
| :--- | :--- | :--- |
| `Pivot.Time` / `EventTime` | Exact historical bar label / timestamp where the extreme occurred. | Chart X-coordinate placement & leg geometry. |
| `Pivot.ConfirmedAt` / `ConfirmedTime` | First **closed** bar label where the reversal threshold (`factor * ATR`) and `MinGap` were satisfied. | Guarantees no lookahead; confirmed pivots never shift or disappear when later bars arrive. |
| `AvailableSince` / `AvailableTime` | `max(pivot.ConfirmedAt, upstream.AvailableSince)` (or `SessionClose(upstream.AvailableSince)` when cascading daily -> hourly). | Determines the earliest moment a downstream degree, snapshot, or backtest consumer may act on the structure. |
| `IsForming` | `true` for the latest still-open candle (`close_time > observed` or sub-step replay). | Excluded from `WilderATR`, excluded from formal pivot confirmation; only probes `PendingSwing` & live breach checks. |

## 2. Exchange Calendars, Holidays & Early Closes (`work/wave/calendar.go`)

Supported built-in offline exchange calendars (`LookupCalendar`):
- `XNYS`: New York Stock Exchange regular (`09:30–16:00 ET`), extended (`04:00–20:00 ET` + overnight slots), full holiday schedule (`New Year`, `MLK Jr`, `Presidents`, `Good Friday` via Easter Sunday algorithm, `Memorial`, `Juneteenth`, `Independence`, `Labor`, `Thanksgiving`, `Christmas` + observed weekend shifts), and scheduled `13:00 ET` early closes (day before Independence Day, Black Friday, Christmas Eve).
- `XSHG` / `XSHE`: Shanghai / Shenzhen equities (`09:30–11:30`, `13:00–15:00 Asia/Shanghai` lunch split).
- `XHKG`: Hong Kong equities (`09:30–12:00`, `13:00–16:00 Asia/Hong_Kong` lunch split).
- `24/7`: Crypto / continuous instruments in UTC with 7-day weekly resampling.

All local wall-clock conversions use Go's embedded `time/tzdata`, handling US Daylight Saving Time (EDT/EST) transitions automatically across `04:00–20:00` and midnight-crossing extended sessions.

## 3. Historical `AsOf` & No Future Leakage

When `AsOf < ObservedAt` (historical inspection or Bar Replay):
1. Daily sessions whose scheduled close `w.Close > AsOf` are excluded (`closedOnly` cutoff — later end-of-day data cannot leak a daily close into an intraday historical snapshot, e.g. `2026-11-27 17:00 UTC` stops at `2026-11-25`).
2. Forming higher-period anchors wait until the closed daily session confirms.
3. Hourly bars starting after `min(AsOf, HourlyObservedAt)` are dropped, and `PriceSlice` strictly respects `FinalClosedSession` and closed hourly bars.

## 4. Intentional Divergence from WaveDesk: No Futures Overnight Proxy

WaveDesk merged `ES=F` / `NQ=F` futures prices into `SPY` / `QQQ` when extended-hours ETF bars were sparse (`backend/providers/yahoo.py:merge_overnight`). **OpenBar explicitly forbids fabricating price bars across instruments.** When extended-hours bars or longer daily histories are unavailable, OpenBar marks omitted periods in `DataQuality` (`OmittedDaily`, `Omitted4H`) and gracefully degrades the top analyzed degree (`3M -> 1M -> 1W -> 1D` or insufficient warning).

## 5. Bar Sanitization & Data Revision Tracking

`NormalizeBars`:
- Rejects zero/negative/NaN/Inf OHLC prices and bars with invalid high/low envelopes; clamps negative volumes to `0`.
- Preserves UTC calendar dates for midnight-UTC daily bars (`Time % 86_400_000 == 0`) while normalizing exchange-open daily bars (`09:30 ET`) to their exchange trading date.
- Deduplicates timestamps (keeping the latest update) and sorts out-of-order inputs, recording counts in `DataQuality`.
- `ComputeDataRevision(daily, hourly)` hashes normalized bar lengths, timestamps, and OHLCV values so adjusted splits, backfills, or data corrections immediately invalidate stale cached `waveAnalysisKey` entries (`waveDataManager`) and mark persisted `wave_snapshots.json` records as `"revised"` (`EndReason = "history-changed"`).

## 6. Replay Truncation Semantics

During chart replay (`work/wave_replay.go`):
- `splitWaveClosedBars()` passes only bars strictly up to the current replay cut, excluding the currently developing bar during sub-bar step replay (`a.replay.subbed()` when more sub-steps remain in the current bucket).
- Multi-timeframe cache keys include `ReplayAt` (`bars[last].T + ivMs`), preventing replay frames from reading or writing live caches.
- Stepping backward or exiting replay invokes `resetWaveReplayState()`, bumping `waveReplayGen` to drop in-flight async MTF callbacks and resetting ephemeral replay snapshot state.
