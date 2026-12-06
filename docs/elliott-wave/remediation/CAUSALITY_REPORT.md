# Causality Report

## R01 reproduction

At baseline `1fee4de`, `EvaluateSeries` called `ResolveLogScale(bars)` before processing any bar. The repro used a prefix with less than a 10x price span and appended future bars that crossed the threshold. The complete run and prefix run differed at the same historical index. A second repro modified only daily bars after an earlier AsOf; `Analyze` changed `ScaleUsed` and `PriceSpanRatio`.

Commands before the correction:

```text
go test -count=1 ./wave -run 'TestEvaluateSeriesZeroLookaheadAndFutureMutationInvariance|TestScaleAutoHistoricalAsOf'
FAIL TestEvaluateSeriesZeroLookaheadAndFutureMutationInvariance: prefix state differed
FAIL TestScaleAutoHistoricalAsOf: future daily bars changed historical Auto analysis
```

## Root cause and correction

`Analyze` built AsOf-filtered `MarketBars`, then made the scale decision from unfiltered `in.Daily`. `EvaluateSeries` used a single scale selected from its full input before the causal per-bar loop. Those decisions contradicted the downstream causal ATR and pivot state machines.

`Analyze` now selects Auto scale from completed sessions retained by its AsOf-bounded `MarketBars`. `EvaluateSeries` calculates independent fixed Linear and Log tracks and selects each timestamp's result from an incremental price-span state containing only completed visible bars and completed parent bars. A forming final bar cannot choose its own scale. Each output records its effective scale and marks scale transitions. The algorithm version is now `wave-v2-causal-auto-scale`.

## Verification

Passing checks on the remediation worktree:

- `go test -count=1 ./wave -run 'TestEvaluateSeriesZeroLookaheadAndFutureMutationInvariance|TestScaleAuto'`
- `go test -count=1 ./pine -run '^TestPineWaveAutoScaleZeroLookahead$'`
- `go test -count=1 ./wave ./pine`
- `go test -race -count=1 ./wave ./pine`
- `go test -count=1 ./...` from `work/` (743 passed across 9 packages)

Prefix invariance and future mutation are tested through the threshold crossing; Analyze is checked against post-AsOf daily mutation; a forming bar is excluded from its own mode decision; and transition output leaves prior states unchanged. Remaining cross-market calendar/time semantics and full native/Pine MTF parity are separate gates and are not established by these tests.
