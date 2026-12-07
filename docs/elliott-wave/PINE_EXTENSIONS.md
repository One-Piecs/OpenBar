# OpenBar Pine Script Elliott Wave Extensions

OpenBar provides native Elliott Wave built-in functions (`wave.*`) in Pine Script v5/v6, backed by `candle/wave`'s unified causal engine (`wave.EvaluateFullSeries` in aligned Full MTF mode, with `wave.EvaluateSeries` dual-track causal Local mode when standalone) and queryable via `wave.mode()`.

## Built-in Function Reference

| Function | Signature | Return Type | Semantics | When Unready (`wave.ready() == false`) |
| :--- | :--- | :--- | :--- | :--- |
| `wave.mode()` | `() -> series string` | `string` | Reports active state provenance (`"full"`, `"local"`, or `"unavailable"` fail-closed when Full context is absent/loading/misaligned). | `"unavailable"` / `"local"` |
| `wave.ready()` | `() -> series bool` | `bool` | Whether a causal active wave candidate exists on the current bar. | `false` |
| `wave.direction()` | `() -> series int` | `int` (`1` / `-1` / `na`) | Active wave leg direction (`1` bullish, `-1` bearish). | `na` |
| `wave.phase()` | `() -> series string` | `string` | Active wave phase label (`"1"`, `"2"`, `"3"`, `"4"`, `"5"`, `"A"`, `"B"`, `"C"`). | `""` |
| `wave.confirmed()` | `() -> series bool` | `bool` | Whether the active wave count is structure-confirmed (`status == "active"`, non-provisional, non-invalidated). | `false` |
| `wave.invalidation()` | `() -> series float` | `float` | Current active structural invalidation / defense boundary price. | `na` |
| `wave.target(n)` | `(n = 1) -> series float` | `float` | Wave target price `1`, `2`, or `3` based on causal reference amplitude and Fibonacci ratios (`na` on `"invalidated"`/`"conflict"`). | `na` |
| `wave.fib(ratio)` | `(ratio) -> series float` | `float` | Price level on the active Fibonacci ruler (honors linear or log-price interpolation). | `na` |
| `wave.parent_direction()` | `() -> series int` | `int` (`1` / `-1` / `na`) | Direction (`1` / `-1`) from the immediately higher active un-invalidated wave degree computed strictly causally. | `na` |

## Causality, Performance & Configuration

1. **Zero Lookahead (`Linear` / `Log` / `Auto`)**: On bar index `i`, `wave.*` observes only bars closed `<= i` (excluding forming final bars and post-`AsOf` future data). `ScaleAuto` uses strictly causal prefix spans (`EvaluateFullSeries` shares `Analyze()`'s completed-session gate; `EvaluateSeries` evaluates dual causal tracks).
2. **Native Full Alignment (`UsesWave`)**: Scripts using any `wave.*` built-in automatically set `Script.UsesWave = true`. Inside OpenBar charts and background alerts (`attachWaveFullEnv` / `attachWaveAlertFullEnv`), precomputed `EvaluateFullSeries` states align 1:1 to bar open timestamps; if MTF context is loading, unsupported, or misaligned, `wave.mode()` fails closed to `"unavailable"` instead of substituting Local mode.
3. **Closed Higher-Timeframe Resampling**: Parent direction and Fibonacci levels honor exchange calendar session close boundaries (`ResolveBarCloseTimeForSession`, `openbar-calendar-v4-authoritative`).
4. **History Indexing (`[k]`) & UI Config Sync**: All numeric/boolean `wave.*` functions support `[k]` lookback, and `application.pineEnv()` forwards full `WaveConfig` (`SchemaVersion = 2`, presets, custom factors, `ScaleMode`, `AllowETFOverlap`, ratios) with `ConfigHash` invalidation.

## Shipped Examples

- [wave_ema.pine](./examples/wave_ema.pine): Elliott Wave direction & impulse phase aligned with EMA 21/55 and wave defense plot.
- [wave_adx.pine](./examples/wave_adx.pine): Confirmed wave count filtered by `ta.dmi(14, 14)` ADX strength.
- [wave_atr.pine](./examples/wave_atr.pine): ATR-buffered invalidation stop and primary wave target.
- [wave_fib.pine](./examples/wave_fib.pine): Live Auto Fibonacci ruler (`0.382` / `0.500` / `0.618` / `1.618`) and golden zone shading.
- [wave_chan_confluence.pine](./examples/wave_chan_confluence.pine): Parent-degree + chart-degree wave confirmation with EMA regime filter.
