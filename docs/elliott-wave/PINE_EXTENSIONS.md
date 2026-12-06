# OpenBar Pine Script Elliott Wave Extensions

OpenBar provides native Elliott Wave built-in functions (`wave.*`) in Pine Script v5/v6, backed directly by `candle/wave`'s zero-lookahead incremental engine (`wave.EvaluateSeries`).

## Built-in Function Reference

| Function | Signature | Return Type | Semantics | When Unready (`wave.ready() == false`) |
| :--- | :--- | :--- | :--- | :--- |
| `wave.ready()` | `() -> series bool` | `bool` | Whether a causal active wave candidate exists on the current bar. | `false` |
| `wave.direction()` | `() -> series int` | `int` (`1` / `-1` / `na`) | Active wave leg direction (`1` bullish, `-1` bearish). | `na` |
| `wave.phase()` | `() -> series string` | `string` | Active wave phase label (`"1"`, `"2"`, `"3"`, `"4"`, `"5"`, `"A"`, `"B"`, `"C"`). | `""` |
| `wave.confirmed()` | `() -> series bool` | `bool` | Whether the active wave count is structure-confirmed (`status == "active"`, non-provisional, non-invalidated). | `false` |
| `wave.invalidation()` | `() -> series float` | `float` | Current active structural invalidation / defense boundary price. | `na` |
| `wave.target(n)` | `(n = 1) -> series float` | `float` | Wave target price `1`, `2`, or `3` based on causal reference amplitude and Fibonacci projection/retracement ratios. | `na` |
| `wave.fib(ratio)` | `(ratio) -> series float` | `float` | Price level on the active Fibonacci ruler (`0.236`, `0.382`, `0.500`, `0.618`, `0.786`, `1.272`, `1.618`, or arbitrary ratio). | `na` |
| `wave.parent_direction()` | `() -> series int` | `int` (`1` / `-1` / `na`) | Direction (`1` / `-1`) from the immediately higher completed wave degree computed strictly causally. | `na` |

## Causality, Performance & Configuration

1. **Zero Lookahead**: On bar index `i`, `wave.*` functions only observe closed bars `0..i` (and if `!env.LastClosed && i == len(bars)-1`, treat bar `i` as forming without locking unclosed ATR or confirmed pivots). Mutating or appending future bars `> i` never alters historical values `<= i`.
2. **Closed Higher-Timeframe Resampling**: `wave.parent_direction()` causally aggregates completed parent buckets using the chart's exchange calendar timezone (`env.Loc`, `env.DayOf`) and never consumes an incomplete forming parent bucket before its scheduled close.
3. **Single Evaluation Per Run**: `ensureWaveRun` caches `EvaluateSeries` once per `Script.Run`, making multi-function access (`wave.ready()`, `wave.direction()`, `wave.fib()`, `wave.target()`) O(N) total across the chart.
4. **History Indexing (`[k]`)**: All numeric/boolean `wave.*` functions provide direct historical indexing across `states[m.i - k]` so conditional expressions and `[1]` lookups remain consistent.
5. **UI Parameter Synchronization**: When an Elliott Wave (`EW`) chart indicator or custom `wavePrefs` sensitivity preset is active, `application.pineEnv()` forwards `WaveConfig` (`preset`, `ATRLength`, `MinGap`, `Factors`, `AllowETFOverlap`, ratios) and includes its canonical config hash in `envKey`, automatically triggering script recalculation on sensitivity changes.

## Shipped Examples

- [wave_ema.pine](./examples/wave_ema.pine): Elliott Wave direction & impulse phase aligned with EMA 21/55 and wave defense plot.
- [wave_adx.pine](./examples/wave_adx.pine): Confirmed wave count filtered by `ta.dmi(14, 14)` ADX strength.
- [wave_atr.pine](./examples/wave_atr.pine): ATR-buffered invalidation stop and primary wave target.
- [wave_fib.pine](./examples/wave_fib.pine): Live Auto Fibonacci ruler (`0.382` / `0.500` / `0.618` / `1.618`) and golden zone shading.
- [wave_chan_confluence.pine](./examples/wave_chan_confluence.pine): Parent-degree + chart-degree wave confirmation with EMA regime filter.
