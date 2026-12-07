# Elliott Wave Engine — Known Limitations & Scope Boundaries

This document explicitly records what the current implementation does **not** cover, in accordance with strict truthfulness and non-fabrication standards:

## 1. Unsupported Wave Patterns (Not Claimed as Supported)

The engine strictly targets standard **5-wave Impulses (`1-2-3-4-5`)** and **3-wave Corrections (`A-B-C`)** ported from WaveDesk. The following classical Elliott patterns are **not implemented** and are never emitted or claimed:
- Ending / Leading **Diagonals** (`Wedges`, 3-3-3-3-3 or 5-3-5-3-5 contracting/expanding structures).
- Contracting / Barrier / Expanding **Triangles** (`A-B-C-D-E`).
- Complex / Double / Triple Combinations (**`W-X-Y`**, **`W-X-Y-X-Z`**, double flats, running flats).

When market price action forms a non-standard triangle or complex sideways combination, the engine conservatively stays on provisional/recount states or reports structural rule conflicts rather than forcing a synthetic complex label.

## 2. Optional Sub-Hour Degrees (`30m`, `15m`, `5m`, `1m`)

- Default top-down cascade uses WaveDesk's validated 6-degree hierarchy (`3M -> 1M -> 1W -> 1D -> 4H -> 1H`).
- Sub-hour degrees (`30m`, `15m`, `5m`, `1m`) exist only behind an explicit opt-in configuration flag (`Config.EnableIntradayExt = true`, labeled experimental in `work/wave/engine.go`), and still require sufficient higher-timeframe daily/hourly context where applicable. Their default ATR reversal multipliers have not been validated against an external Python WaveDesk baseline (since WaveDesk stops at `1H`).

## 3. No Futures Overnight Proxy Fabrication

- Unlike WaveDesk (`merge_overnight`), OpenBar never synthesizes missing equity/ETF overnight hourly candles from `ES=F` or `NQ=F` futures prices. Symbols without extended-hours upstream data show RTH/available bars cleanly along with `Omitted4H` diagnostics.

## 4. Scenario Paths Are Conditional Trajectories (Not Probabilities)

- S1/S2/S3 scenarios and Chan-Wave alignment scores (`-100..+100`) reflect deterministic structural geometry and indicator agreement relative to invalidation boundaries.
- Neither the scenarios nor the alignment score represent statistical probabilities, machine-learning predictions, or historically calibrated win rates.

## 5. Pine Script `wave.*` Multi-Degree Context

- Inside OpenBar charts and alerts (`attachWaveFullEnv` / `attachWaveAlertFullEnv`), Pine `wave.*` consumes precomputed causal `EvaluateFullSeries` state sharing `analyzeFromMarketBarsWithCounts` with native analysis; when MTF history is still loading, unsupported, or misaligned, Full mode fails closed (`wave.mode() == "unavailable"`).
- Standalone `cmd/pinecheck` without MTF daily/hourly injection runs in `Local` single-series mode unless precomputed states are supplied.

## 6. Authoritative Calendar Coverage & Legacy v1 Preset Migration

- Bundled offline calendar schedules (`openbar-calendar-v4-authoritative`) cover `XNYS` (`1998–2027`) and `XSHG`/`XSHE`/`XHKG` (`2020–2026`), plus `24/7` crypto. Unsupported exchanges and historical bars outside those years fail closed cleanly (`ErrUnsupportedCalendar` / `ErrCalendarOutOfCoverage`).
- Saved legacy v1 indicator `Params` arrays without a `SchemaVersion = 2` `Wave` object cannot distinguish user-edited default `2` on `Fine` preset from the old untouched generic default `2` on first load (`remediation/KNOWN_LIMITATIONS.md`).
