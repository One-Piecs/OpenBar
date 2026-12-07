# Remediation Known Limitations & Honest Boundaries (`KNOWN_LIMITATIONS.md`)

In accordance with strict non-fabrication standards, the following scope limits and unverified items remain open and explicitly documented:

1. **Authoritative Offline Calendar Coverage Horizon (`openbar-calendar-v4-authoritative`)**:
   - Bundled offline holiday and half-day tables cover `XSHG`/`XSHE`/`XHKG` for **`2020-01-01` .. `2026-12-31`** and `XNYS` for **`1998-01-01` .. `2027-12-31`**.
   - Historical bars outside bundled coverage dates or unsupported exchange calendars (`LSE`, `TSE`, `CFE`, `UNKNOWN`, empty name) fail closed with `ErrCalendarOutOfCoverage` / `ErrUnsupportedCalendar` (`projectedSessionWindowFor` generates forward scenario axes only, never historical sessions).
   - Future years beyond `2026-12-31` (`XSHG`/`XSHE`/`XHKG`) or `2027-12-31` (`XNYS`) require calendar table updates (`CalendarVersion` bump) before production historical analysis in those years.
2. **Legacy v1 Indicator Preset Schema (`work/indicator.go`)**:
   - Upgraded UI persistence uses `waveIndicatorConfig` (`SchemaVersion = 2`) with explicit `BasePreset` and override bits (`ATRLengthOverridden`, `MinGapOverridden`, `FactorsOverridden`, etc.).
   - However, pre-existing saved settings in legacy v1 numeric `ind.Params` arrays without a `Wave` object cannot distinguish "user explicitly edited `Fine` preset's `MinGap` back to `2`" from "legacy untouched generic default `2`"; during migration from v1, `MinGap == 2` on `Fine` normalizes to Fine's default `1` unless already migrated to `SchemaVersion = 2`.
3. **Sub-Hour Intraday Extensions (`30m`, `15m`, `5m`, `1m`)**:
   - Explicitly gated behind `Config.EnableIntradayExt = true` and `chartWaveDegree` fail-closed guards. They do **not** have an external Python WaveDesk reference baseline (WaveDesk stops at `1H`), and default ATR multipliers for sub-hour bars remain empirical rather than externally golden-tested.
4. **Classical Elliott Patterns Not Implemented**:
   - Only standard 5-wave impulses (`1-2-3-4-5`) and 3-wave corrections (`A-B-C`) from WaveDesk are supported. Ending/leading diagonals, `A-B-C-D-E` triangles, and complex `W-X-Y` / `W-X-Y-X-Z` combinations are intentionally unsupported.
5. **Pine Script Standalone Multi-Timeframe Context**:
   - In OpenBar desktop charts/alerts with active MTF context (`attachWaveFullEnv` / `attachWaveAlertFullEnv`), Pine scripts consume `EvaluateFullSeries` aligned to native MTF state. When MTF daily/hourly history is still loading, incomplete, or invoked in standalone `cmd/pinecheck` without MTF context, Full mode fails closed (`wave.mode() == "unavailable"`, `wave.ready() == false`) rather than substituting Local approximations.
6. **Point-in-Time Feed Provenance & Live Network Environment**:
   - All default test suites stub HTTP/WebSocket feeds (`testApp()`). Real Longbridge Hub / Yahoo / Eastmoney / Tencent live responses do not universally carry historical "as-originally-published" adjustment revision timestamps, so `replay_reconstructed` replays today's adjusted historical OHLCV truncated causally at `AsOf`.
   - `CANDLE_SHOTS` screenshot capture tests (3 tests in `wave3_test.go`, `wave_ui_test.go`, `wave4_test.go`) skip by default when `CANDLE_SHOTS` env var is unset; interactive Windows 10/11 GUI rendering was not executed on this macOS host (`GOOS=windows GOARCH=amd64 go vet` and `go build` succeeded on macOS, while Windows runtime execution waits on GitHub CI `windows-latest`).
7. **Cauchy/Throughput Cost of Causal Dual-Track `ScaleAuto` (`EvaluateSeries`)**:
   - Eliminating `ScaleAuto` future lookahead requires maintaining Linear and Log causal state tracks in `EvaluateSeries` (increasing `100K` bar `EvaluateSeries` latency from `38.39 ms` to `655.37 ms` for `ScaleAuto`, while single-mode `EvaluateFullSeries` on interactive `Daily_500` runs in `31.28 ms` and interactive chart fallback runs in `p50=2.23 ms`).
8. **Conditional Trajectories, Not Statistical Win Rates**:
   - S1/S2/S3 scenarios, `wave_snapshots.json`, and Chan-Wave Confluence scores (`-100..+100`) are deterministic geometric indicators and must not be interpreted as statistical probabilities or live brokerage execution advice.
