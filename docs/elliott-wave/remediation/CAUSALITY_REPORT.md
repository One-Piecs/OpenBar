# Causality & Zero-Lookahead Verification Report (`CAUSALITY_REPORT.md`)

**Algorithm Version**: `wave-v5-unified-causal` · **Status**: **PASS** (Zero lookahead verified across Linear / Log / Auto, Full / Local Pine, Replay & Snapshots)

## 1. Confirmed Baseline Defects & Fixes

### 1.1 `Analyze` & `EvaluateSeries` `ScaleAuto` Lookahead (`R01`)
- **Baseline defect**: `Analyze` chose `ScaleAuto` from raw unfiltered `in.Daily`; `EvaluateSeries` resolved a single scale from the entire `bars` slice before starting its bar loop; `EvaluateFullSeries` and `autoScaleSpan.add` had subtle metadata/open-price omissions.
- **Root-cause fix**:
  - `Analyze` filters sessions closed `<= AsOf` into `visibleDaily` before calling `cfg.ResolveLogScale`, recording causal `ScaleUsed`, `ScaleTransitionFrom`, `ScaleTransitionAt`, and `PriceSpanRatio` (`work/wave/engine.go`).
  - `EvaluateSeries` evaluates fixed Linear and Log causal tracks independently and selects per bar using incremental `autoScaleSpan` (tracking `Open`/`High`/`Low`/`Close`, keeping forming bars unable to trigger a scale shift, and latching `ScaleRecount`).
  - `ComputeDataRevisionAll` includes optional sub-hour `IntradayExt` inputs.

### 1.2 Replay Truncation, Unresolved Closes & Forming Bars (`R04`, `R11`)
- `NewMarketBars` filters raw daily and hourly inputs strictly against `AsOf` and exchange calendar close boundaries *before* `NormalizeBars` so post-`AsOf` invalid/duplicate bars never leak into `DataQuality` or `DataRevision`.
- Unresolved historical hourly `CloseTime` inputs fail closed rather than defaulting `CloseTime == 0` to `Open`.
- Replay preserves real feed `ObservedAt` alongside historical `AsOf` (`DataProvenance = "replay_reconstructed"`).
- `newWaveSnapshot` freezes confirmed `"active"` setups only (excluding `"provisional"`), uses `res.AsOfMs`, marks same-bar defense+target hits `Ambiguous = true` (`EndReason = "defense-target-same-bar"`), and keeps replay snapshots strictly isolated in memory (`series.wave.replay`).

## 2. Causality Property & Regression Evidence

All checks ran under Go Race Detector on commit `617001c` and post-edit `e238a1a`:
- **`TestGoldenParity`** (`work/wave/parity_test.go`): All 8 WaveDesk golden fixtures pass field-by-field (`1e-6` float tolerance), including `golden_early_close_asof.json` (`13:00 ET` Black Friday cutoff).
- **`TestPropertyPrefixInvariance`** (`work/wave/property_test.go`): Prefix `bars[:65]` matches `bars[:90]` at bar `64` across `ScaleLinear`, `ScaleLog`, and `ScaleAuto` in `Analyze`, `EvaluateSeries`, and `EvaluateFullSeries`.
- **`TestPropertyFutureMutationInvariance`** (`work/wave/property_test.go`): Mutating post-`AsOf` bars (`12x–18x` shocks) produces identical `Chain`, `ScaleUsed`, and `DataRevision` in both historical replay and strictly future live bars.
- **`TestPropertyNormalizeBarsPermutationInvarianceAndReplayEquivalence`** (`work/wave/property_test.go`): Step-by-step `Analyze(AsOf)` matches `EvaluateFullSeries` projected via `ProjectBarWaveState`.
- **`TestWaveBuiltinsZeroLookaheadUnderFutureMutation`** & **`TestPineWaveAutoScaleZeroLookahead`** (`work/pine/wave_test.go`): Zero future leakage in Pine `wave.*`.
