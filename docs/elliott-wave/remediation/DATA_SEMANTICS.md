# Wave Engine Data & Time Semantics (`DATA_SEMANTICS.md`)

**Contract Version**: `AlgorithmVersion = "wave-v5-unified-causal"` · `CalendarVersion = "openbar-calendar-v4-authoritative"`

## 1. Canonical Time & Bar Lifecycle Fields

Every bar and derived Elliott Wave artifact carries explicit UTC millisecond and calendar-local string fields:

1. **`Time` (`BarOpenTime`)**: Upstream bar open timestamp (UTC ms). Normalized by `NormalizeBars` which removes `<= 0` / NaN / Inf OHLCV bars, clamps negative volume to `0`, deduplicates matching timestamps (retaining latest), sorts chronologically, and populates `DataQuality`.
2. **`CloseTime` (`BarCloseTime`)**: Resolved exclusively via `ResolveBarCloseTimeForSession(calName, session, interval, open)`:
   - `XNYS`: regular `09:30–16:00 ET` (13:00 ET on bundled early-close dates); ETH `04:00–20:00 ET` (17:00 ET early close); overnight `20:00–04:00 ET` assigned to next open `T+1` session day (rejected if `T+1` is a holiday).
   - `XSHG` / `XSHE`: `09:30–11:30`, `13:00–15:00 Asia/Shanghai` (intraday closes respect lunch `BreakStart` clipping; weekend makeup workdays never treated as trading days).
   - `XHKG`: `09:30–12:00`, `13:00–16:00 Asia/Hong_Kong` (`12:00` on bundled half-days; pre-SWT full-day severe weather closures included 2020–2026).
   - `24/7`: continuous UTC intervals (`open + span`, `1d/1w/1M/3M` UTC period buckets).
   - Daily period (`Time % 86_400_000 == 0` UTC midnight or exchange-open `09:30` local) maps to trading date via `calendarDateForOpen` and resolves closing bell in exchange timezone (`time/tzdata` DST-aware).
   - Historical hourly inputs with `CloseTime == 0` whose session close cannot be resolved fail closed before `NormalizeBars`.
3. **`ConfirmedAt` / `ConfirmedTime`**: First closed bar timestamp at which `factor * ATR` reversal and `MinGap` confirmed the pivot (`ConfirmedTime > EventTime`).
4. **`AvailableSince` / `AvailableTime`**: Earliest causal consumption instant (`max(pivot.ConfirmedTime, parent.AvailableTime)` across MTF cascade).
5. **`AsOf` & `ObservedAt`**:
   - Live mode (`AsOf == ObservedAt`): Latest session overlapping `[Open, Close]` where `AsOf < CloseTime` is marked `LatestIsForming = true` (`IsForming`), excluded from Wilder ATR, pivot confirmation, and `ScaleAuto` transition decisions.
   - Replay mode (`AsOf < ObservedAt`): `ObservedAt` preserves wall-clock feed acquisition time (`DataProvenance = "replay_reconstructed"`); bars with `CloseTime > AsOf` or incomplete higher-degree buckets are truncated before normalization.

## 2. Full Revision Identity & Cache Invalidation

`ComputeAnalysisRevision(mbDataRev, dataSource, calendarVersion, session, adjustment, asOfMs)` combined with `cfg.Hash()` and `ReplayAt` guarantees stale cache impossibility across:
- Any historical bar insert, removal, or OHLCV edit (`ComputeDataRevisionAll` hashes daily + hourly + sub-hour slices — never length/last-close shortcuts).
- Source switching (`DataSource`), dividend adjustment (`Adjustment`), session mode (`rth`/`eth`/`default`), calendar rules (`CalendarVersion`), scale preference (`RequestedScale` + resolved `EffectiveScale`), or `ReplayAt`.
- Event-driven `chartRev` in `addBars` ensures zero O(N) full-history hashing per UI paint frame while immediately invalidating on real bar edits.
