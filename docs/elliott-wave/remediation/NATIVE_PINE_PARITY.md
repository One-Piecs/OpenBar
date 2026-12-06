# Native and Pine Parity Report

## Reproduction

A temporary deterministic probe built 1,000 24/7 hourly bars with `waveZigZagBars`, aggregated those same bars into daily OHLCV, then compared native `wave.Analyze` at the latest AsOf with Pine's per-bar `wave` state on the hourly series. The probe output was:

```text
native dir/phase/parent=1/subdivision/1 status=active closed=1000
Pine=1/B/1 status=invalidated
```

This establishes a real difference in phase and lifecycle even though direction and parent direction happened to match for this sample. It does not quantify all output differences.

## Root cause

Native `Analyze` creates session-aware daily and hourly frames and runs its full degree cascade with cross-degree constraints, candidate selection, and scenario/Fibonacci construction. Pine `ensureWaveRun` runs `EvaluateSeries` on the current chart series and synthesizes only a simplified next-parent series. There is no existing adapter that provides native Full historical states to Pine.

## Safety change in this pass

Pine now has explicit `WaveMode` and optional precomputed `WaveStates` plus their bar-open timestamps. In `full` mode, absent, length-mismatched, or timestamp-mismatched states yield unavailable values; Pine does not silently calculate a Local substitute. `wave.mode()` reports `local`, `full`, or `unavailable`. The empty mode preserves existing Local behavior for scripts that have not opted into Full state.

`TestWavePineFullContextMissingData` and `TestWavePineFullContextUsesAlignedHistoricalStates` cover the injection contract, historical lookup, and fail-closed alignment.

## Status and limits

R05 is **PARTIAL**. No application producer currently computes and injects the native Full state series. The same-input native/Pine phase, Fibonacci, targets, invalidation lifecycle, parent state, replay batch, and quant API parity tests remain outstanding. Current Pine default behavior is Local and is not suitable as a substitute for a validated native Full strategy state. This issue blocks claims that the two adapters share one calculation kernel and blocks full Quant Workbench parity acceptance.
