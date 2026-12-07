# Native Engine & Pine Script Parity Report (`NATIVE_PINE_PARITY.md`)

**Status**: **PASS** (Unified causal calculation path landed in commit `404afe1` + hardened in `796efb3`)

## 1. Baseline Divergence (Reproduced at `1fee4de`)

- **Repro**: Comparing native `wave.Analyze` against Pine `wave.*` (`EvaluateSeries`) on the same 1,000-bar `24/7` hourly series + aggregated daily series produced divergent states (`native dir=1 phase=subdivision status=active` vs `Pine dir=1 phase=B status=invalidated`).
- **Root Cause**: Native mode ran top-down multi-degree `analyzeFromMarketBarsWithCounts`, while Pine ran single-chart `EvaluateSeries` with simplified parent aggregation, unlatched invalidation resets, and incomplete target/Fib constraints.

## 2. Unified Causal Kernel Architecture (`work/wave/full_series.go`)

1. **Shared Execution Path**: `EvaluateFullSeries(in FullSeriesInput, cfg Config)` runs incremental pivot/regime tracking across `in.ChartBars` and invokes the exact same `analyzeFromMarketBarsWithCounts` core as native `Analyze()`, projecting each bar's state via `ProjectBarWaveState` (`Ready`, `Direction`, `Phase`, `Confirmed`, `PivotConfirmed`, `Invalidation`, `Target1..3`, `Fib236..Fib1618`, `ParentDirection`, `Status`, `EffectiveScale`, `ScaleTransition*`).
2. **Chart & Alert Injection**:
   - `work/pine/run.go`: Tracks `Script.UsesWave = true` whenever any `wave.*` built-in is compiled.
   - `work/wave_indicator.go`: `attachWaveFullEnv` & `attachWaveAlertFullEnv` precompute/cache causal Full states in bounded `fullSeriesLRU` (`32` entries / `32 MiB`) and wire them into `work/pane.go` and `work/alerts.go`.
3. **Fail-Closed Alignment Guard (`work/pine/wave.go`)**:
   - When `UsesWave` is active in Full mode (`WaveMode == "full"`), missing, loading (`pineWaveBusy`), length-mismatched, or timestamp-misaligned Full states return `wave.mode() == "unavailable"` and `wave.ready() == false` — **never** silently substituting Local calculations.
   - Local mode (`EvaluateSeries`) was also repaired to latch `countInvalidated` until recount, check `BoundsForWithScale`, clip targets, suppress `Target1..3` on `"invalidated"`/`"conflict"`, and compute log-space custom `wave.fib(ratio)`.

## 3. Parity Verification Results

- `work/wave/full_series_test.go`: `TestEvaluateFullSeriesCausalAndParity` (100% bar-for-bar match against `Analyze` across 140 daily and 100 hourly bars), `TestEvaluateFullSeriesParentInvalidatedAndLogScale`.
- `work/pine/wave_test.go`: Full vs Local isolation, misaligned timestamp fail-closed (`"unavailable"`), log-space `wave.fib(ratio)`.
- `work/wave_pine_parity_test.go`: End-to-end native `Analyze` vs `attachWaveFullEnv` vs `attachWaveAlertFullEnv` parity on UI chart & alerts (plus 5/5 `docs/elliott-wave/examples/*.pine` passing `go run ./cmd/pinecheck`).
- `BenchmarkEvaluateFullSeries500/Daily_500`: **`31.28 ms/op`** (`93.1 MB`, `313,105 allocs`) on Apple M5 (`e238a1a`).
