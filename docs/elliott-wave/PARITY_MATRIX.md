# WaveDesk -> OpenBar Parity Matrix (`PARITY_MATRIX.md`)

**WaveDesk Source Commit**: `824e95695460d845076d3a03347478ac62a3ce8e`
**OpenBar Target Branch**: `feat/elliott-wave-engine` (base `ee9d9ae7f12d71d3d5cec50d2a0afc0917d50c94`)

Status Legend: `pending` | `in_progress` | `done` | `intentional-delta`

## 1. Backend Algorithms (`backend/`)

| WaveDesk Source | Feature / Responsibility | Target OpenBar File & Symbol | Tests | Status |
| :--- | :--- | :--- | :--- | :--- |
| `backend/bars.py` (`DAILY_LEVELS`, `HOURLY_LEVELS`, `LEVELS`) | 6-degree hierarchy (`3M`..`1H`) | `work/wave/types.go` (`DailyDegrees`, `HourlyDegrees`, `StandardDegrees`) | `engine_test.go` | done |
| `backend/bars.py` (`calendar`, `session_slots`, `FREQUENCIES`) | Exchange calendars (`XNYS` holidays/early closes, `XSHG`, `XHKG`, `24x7`), DST | `work/wave/calendar.go` (`CalendarSpec`, `SessionSlots`) | `calendar_test.go` | done |
| `backend/bars.py` (`MarketBars.__init__`, `sample`, `_load_hours`, `_load_extended_hours`, `_sample_four_hours`) | Causal `as_of` cutoff, 3M/1M/1W/1D/4H/1H resampling with `high_on`/`low_on` & `omitted_periods` | `work/wave/calendar.go` (`NewMarketBars`, `Sample`, `SampleFourHours`) | `calendar_test.go`, `parity_test.go` | done |
| `backend/bars.py` (`session_close`, `hour_anchor`, `sample_after`, `price_slice`, `future_dates`) | Anchor mapping, causal slicing, calendar-aligned future timestamps | `work/wave/calendar.go` (`SessionClose`, `HourAnchor`, `SampleAfter`, `PriceSlice`, `FutureDates`) | `calendar_test.go`, `parity_test.go` | done |
| `backend/pivots.py` (`Pivot`, `Swing`, `Detection`) | Confirmed & pending pivot data models with causal time fields | `work/wave/types.go` (`Pivot`, `Swing`, `Detection`) | `engine_test.go` | done |
| `backend/pivots.py` (`wilder_atr`) | Wilder ATR(N), forming-bar exclusion | `work/wave/atr.go` (`WilderATR`, `ATRState`) | `engine_test.go`, `parity_test.go` | done |
| `backend/pivots.py` (`detect`) | Causal ATR reversal detection, `beyond`, non-shifting confirmed pivots, forming probe | `work/wave/pivots.go` (`Detect`, `PivotDetector`) | `engine_test.go`, `causality_test.go`, `parity_test.go` | done |
| `backend/rules.py` (`IMPULSE`, `CORRECTION`, `Boundary`, `Count`) | Wave templates & invalidation bounds | `work/wave/types.go`, `work/wave/rules.go` | `engine_test.go` | done |
| `backend/rules.py` (`impulse_violation`, `read_count`, `root_candidates`, `child_candidates`, `active_boundary`) | Iron rules 1/2/3, ETF 3% overlap, Wave 5 length cap, candidate scoring & pruning | `work/wave/rules.go` (`ImpulseViolation`, `ReadCount`, `RootCandidates`, `ChildCandidates`, `ActiveBoundary`) | `engine_test.go`, `parity_test.go` | done |
| `backend/engine.py` (`PRESETS`, `ROOT_REQUIREMENTS`) | Fine / Standard / Macro sensitivity presets & top-level insufficiency cascade | `work/wave/config.go`, `work/wave/multitimeframe.go` | `engine_test.go`, `scenarios_test.go`, `parity_test.go` | done |
| `backend/engine.py` (`crossed`, `completed_legs_violation`, `bounds_for`) | Boundary breach scan (fixing empty `hour_prices` guard) & skipped lower-degree extreme check | `work/wave/validation.go` (`Crossed`, `CompletedLegsViolation`, `BoundsFor`) | `engine_test.go`, `parity_test.go` | done |
| `backend/engine.py` (`analyze`) | Full 6-degree cascade, parent->child anchor & constraints, chain string | `work/wave/engine.go` (`Analyze`) | `engine_test.go`, `scenarios_test.go`, `parity_test.go` | done |
| `backend/subdivision.py` (`nested_layers`, `historical_group`, `live_group`, `root_prefix`, `skeleton_for`) | Multi-degree parent skeleton + historical/live subwave nesting & display coverage window | `work/wave/subdivision.go` (`NestedLayers`, `HistoricalGroup`, `LiveGroup`, `RootPrefix`, `SkeletonFor`) | `engine_test.go`, `parity_test.go` | done |
| `backend/fibonacci.py` (`RETRACEMENTS`, `EXTENSIONS`, `build_ruler`, `price_position`, `pullback_origin`, `confirmed_cycles`, `hourly_pullback_ruler`, `level_ruler`) | Auto Fib anchor selection, 7 ratios, golden zone, confirmed vs provisional state | `work/wave/fibonacci.go` (`BuildRuler`, `FibPricePosition`, `LevelRuler`) | `scenarios_test.go`, `parity_test.go` | done |
| `backend/scenarios.py` (`waiting`, `reference_amplitude`, `next_extensions`, `projections`, `directional_levels`, `target_guidance`, `describe_scenarios`) | 3 conditional scenarios (`follow`/`pullback`/`deep_pullback`/`extend`/`range`/`break`) + structured bilingual summaries | `work/wave/scenarios.go` (`Waiting`, `ReferenceAmplitude`, `NextExtensions`, `Projections`, `DescribeScenarios`) | `scenarios_test.go`, `parity_test.go` | done |
| `backend/data.py` (`normalize`, `HistoryStore`) | OHLCV sanitization, dedupe, revision tracking, bounded local cache | `work/wave/calendar.go` (`NormalizeBars`), `work/wave_data.go` (`waveDataManager`) | `calendar_test.go`, `wave_data_test.go` | done |
| `backend/providers/yahoo.py` (`merge_overnight` futures proxy) | Fabricating SPY/QQQ overnight bars from `ES=F`/`NQ=F` | **Explicitly Omitted** — OpenBar uses real Longbridge Hub / exchange feeds & reports insufficient data honestly | `wave_data_test.go` | intentional-delta |
| `backend/main.py` (`settings`, `/api/waves/{symbol}`) | Config parameter mapping & read-only Go/UI state exposure | `work/wave/engine.go`, `work/wave_indicator.go`, `work/settings.go` | `wave_ui_test.go`, `engine_test.go` | done |

## 2. Frontend UI & Visualization (`frontend/`) -> OpenBar Native MyGo

| WaveDesk Source | Feature / Responsibility | Target OpenBar File & Symbol | Tests | Status |
| :--- | :--- | :--- | :--- | :--- |
| `frontend/app.js` (`WavePath`, `WaveMarks`) | Solid confirmed waves, dashed pending/skeleton waves, pivot dots, collision-avoided wave/parent marks | `work/wave_draw.go` (`drawWave`) | `wave_ui_test.go` | done |
| `frontend/app.js` (`BoundaryLabels`, `hardLines`) | Invalidation horizontal dashed lines & inherited parent vs local labels | `work/wave_draw.go` (`drawWaveBounds`) | `wave_ui_test.go` | done |
| `frontend/app.js` (`FibonacciRuler`) | Golden zone shading, 7 Fib lines, right-aligned de-overlapped Fib labels + leaders | `work/wave_draw.go` (`drawWaveFibRuler`, `drawAutoFib`) | `wave_ui_test.go` | done |
| `frontend/app.js` (`futureSlots`, `paths`) | Conditional scenario dashed paths projecting onto future time axis | `work/wave_draw.go` (`drawWaveScenarios`) | `wave_ui_test.go` | done |
| `frontend/index.html` (`#settings`, preset buttons, params) | Sensitivity presets (Fine/Standard/Macro), ATR factors, min gap, ETF overlap, layer visibility & styles | `work/wave_indicator.go`, `work/settings.go`, `work/indicator_view.go` | `wave_ui_test.go`, `english_test.go` | done |
| `frontend/index.html` (`aside.rail`: hierarchy, ruler summary, 3 scenarios) | Right-side multi-degree panel, Fib summary, scenario checkboxes, insufficiency/conflict warnings | `work/wave_detail_view.go` (`watchWaveDetail`), `work/watchlist.go` | `wave_ui_test.go`, `english_test.go` | done |
| `frontend/app.js` (Light/Dark theme toggle) | Full Light & Dark palette adaptation | `work/wave_draw.go`, `work/wave_detail_view.go` | `wave_ui_test.go` | done |

## 3. OpenBar-Specific Capabilities Beyond WaveDesk

| Capability | OpenBar File & Symbol | Tests | Status |
| :--- | :--- | :--- | :--- |
| Causal Replay & Frozen Wave Snapshots (`wave_snapshots.json`) | `work/wave_snapshot.go`, `work/wave_replay.go`, `work/replay.go` | `wave_causality_test.go` | done |
| OpenBar Private Pine Extensions (`wave.*`) | `work/pine/wave.go`, `work/pine/run.go`, `work/scripts.go` | `work/pine/wave_test.go`, `cmd/pinecheck` | done |
| Chan + Wave Independent Confluence | `work/wave_confluence.go`, `work/wave_detail_view.go` | `wave_confluence_test.go` | done |
| Bilingual zh-CN / en Localization | `work/lang/en.go` | `work/lang/lang_test.go`, `TestEnglishShowsNoChinese` | done |
| Cached Full-Series Native/Pine Kernel (`EvaluateFullSeries`) | `work/wave/full_series.go`, `work/wave_indicator.go` (`attachWaveFullEnv`) | `full_series_test.go`, `wave_pine_parity_test.go` | done |
| Authoritative Offline Calendars & ETH Overnight (`openbar-calendar-v4-authoritative`) | `work/wave/calendar_data.go`, `work/wave/calendar.go` | `calendar_test.go`, `wave_time_semantics_test.go` | done |
| Golden SHA-256 Manifest, 15 Regimes & 8 Property Tests | `tools/wave_golden_manifest.go`, `work/wave/{parity,regimes,property}_test.go` | `parity_test.go`, `regimes_test.go`, `property_test.go` | done |
| Offline UI Screenshots & HTML Reports | `docs/elliott-wave/REPORT.html`, `docs/elliott-wave/remediation/REPORT.html` | `wave_ui_test.go`, `wave_r11_test.go` | done |

## 4. Documented Intentional Deltas & Upstream Bug Fixes

1. **No Futures Overnight Proxy (`backend/providers/yahoo.py:merge_overnight`)**: OpenBar never fabricates SPY/QQQ extended-hours candles using `ES=F`/`NQ=F` futures prices. Missing sessions stay explicit as data gaps (`OmittedDaily`/`Omitted4H`) or insufficient-history degradation.
2. **Guard Against Empty `HourPrices` in `Crossed` (`backend/engine.py:39`)**: Python's `market.hour_prices.index[0][:10]` raises `IndexError` when hourly history is absent during an hourly breach scan. `work/wave/validation.go` (`Crossed`) checks `FirstHourDay()` safely without panicking.
3. **Configurable `ATRLength` (`backend/pivots.py:detect`)**: WaveDesk hardcoded `14` inside `detect()` despite accepting an ATR period elsewhere; `work/wave/pivots.go` honors `cfg.ATRLength` everywhere (`DefaultATRLength = 14` matches WaveDesk defaults).
4. **Daily UTC Midnight Normalization (`work/wave/calendar.go:NormalizeBars`)**: Preserves calendar dates for `00:00 UTC` daily bars alongside exchange-local session timestamps (`09:30 NY`) so date keys match both exchange feeds and synthetic daily series.
6. **Unified Native/Pine Kernel & Causal `ScaleAuto` (`V1.1 Remediation`)**: `EvaluateFullSeries` shares `analyzeFromMarketBarsWithCounts` with `Analyze`, `ScaleAuto` runs causal prefix-only track selection without scanning future bars, parent invalidations propagate to block child degrees, and unsupported/out-of-coverage calendars fail closed cleanly (`remediation/REPORT.html`).
