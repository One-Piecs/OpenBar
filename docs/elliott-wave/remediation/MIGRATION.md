# Remediation Migration Notes (`MIGRATION.md`)

## 1. Engine & Calendar Versions

- **AlgorithmVersion**: bumped from `"wave-v1"` to **`"wave-v5-unified-causal"`** (`work/wave/types.go`).
- **CalendarVersion**: bumped to **`"openbar-calendar-v4-authoritative"`** (`work/wave/calendar_data.go`).
- Cache keys (`waveAnalysisKey`, `waveFullSeriesKey`) embed both identifiers; any persisted analysis cache computed under older versions is automatically treated as stale and recomputed.

## 2. Indicator Persistence Schema (`SchemaVersion = 2`)

`indicator.Wave` (`*waveIndicatorConfig` in `work/indicator.go`) now persists explicit user intent alongside numeric `ind.Params`:

```go
type waveIndicatorConfig struct {
    SchemaVersion          int
    BasePreset             wave.Preset // "fine", "standard", "macro", "custom"
    ATRLength              int
    ATRLengthOverridden    bool
    MinGap                 int
    MinGapOverridden       bool
    AllowETFOverlap        bool
    AllowOverlapOverridden bool
    ScaleMode              wave.ScaleMode
    ScaleModeOverridden    bool
    Factors                map[wave.Degree]float64
    FactorsOverridden      map[wave.Degree]bool
}
```

- **Legacy v1 Upgrade**: On load (`ind.fix()`), indicators missing `Wave` (`SchemaVersion < 2`) migrate non-default numeric parameters relative to the indicator's chosen preset (for `Fine`, untouched legacy generic `MinGap == 2` normalizes to `1`). Once saved, `SchemaVersion = 2` preserves even explicit overrides equal to generic defaults.
- **UI Reset Action**: `"恢复预设默认"` (`"Reset to Preset"`) clears all `*Overridden` flags cleanly and restores exact preset defaults.
- **`Settings` Sync (`wavePrefs.toWaveConfig`)**: Compares explicit preferences against Standard defaults so choosing `Fine` or `Macro` never re-applies untouched Standard defaults.

## 3. Breaking Behavioral Tightening (Fail Closed)

1. **Unknown Markets & Outside-Coverage Dates**: `LookupCalendar("UNKNOWN")` returns `"UNSUPPORTED"` instead of falling back to `XNYS`. `Analyze` / `EvaluateFullSeries` return `ErrUnsupportedCalendar` / `ErrCalendarOutOfCoverage` rather than inventing exchange hours.
2. **Sub-Hour Degrees (`30m`, `15m`, `5m`, `1m`)**: `chartWaveDegree` preserves exact case (`"1m" -> Degree1m`, `"1M" -> Degree1M`) and sub-hour analysis fails closed unless `Config.EnableIntradayExt == true`. Weekly/monthly chart intervals (`"1w"`, `"1M"`) preserve native degree instead of re-aggregating as daily bars.
3. **Pine Script `wave.*` Mode**: Scripts calling any `wave.*` built-in automatically set `Script.UsesWave = true` (`work/pine/run.go`) and evaluate against native MTF `EvaluateFullSeries` states (`attachWaveFullEnv`) when MTF history is aligned; missing/loading MTF context returns `"unavailable"` in Full mode instead of silent Local fallback.
4. **Wave Snapshots (`wave_snapshots.json`)**: Only confirmed `"active"` setups create frozen snapshots (`"provisional"` is excluded); same-bar defense breach + target reach records `Ambiguous = true` with `Status = "invalidated"`, `EndReason = "defense-target-same-bar"`; stale `"local"` snapshots archive as `"superseded"` (`"full-mtf-ready"`) even if Full analysis yields no active setup.
