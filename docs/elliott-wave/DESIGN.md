# OpenBar Elliott Wave Analysis Engine — Technical Design (`DESIGN.md`)

## 1. Baseline Metadata

- **Target Repository**: `One-Piecs/OpenBar`
- **Base Branch**: `origin/feat/chan-chart-overlay`
- **Remediation Branch**: `fix/wave-engine-correctness` (from baseline `1fee4deef222d8611d9debb2f4e64343b1ceb9c2`)
- **Reference Project**: `https://github.com/3YI29/WaveDesk` (MIT License, commit `824e95695460d845076d3a03347478ac62a3ce8e`)
- **Architecture Pattern**: Unified Pure Go Causal Engine (`work/wave/`, `wave-v5-unified-causal`) + Latest-Wins MyGo Native Chart & Detail Panel (`work/wave_*.go`) + Aligned Pine Full Extensions (`work/pine/wave.go`)
- **V1.1 Remediation Suite**: See [`remediation/REPORT.html`](remediation/REPORT.html) & [`remediation/DESIGN.md`](remediation/DESIGN.md)

---

## 2. Architectural Goals & Hard Boundaries

1. **Pure Go Wave Core (`candle/wave`)**:
   - Zero dependency on `github.com/egoist/mygo`, HTTP clients, disk storage, `pine`, or OpenBar UI state (`package main`).
   - Reusable directly by OpenBar Desktop UI, Pine Script runtime (`work/pine`), local Agent API, and future Quant Workbench pipelines.
2. **Engine Independence (Wave vs Chan)**:
   - Elliott Wave (`work/wave`, `wave_*`) and Chan Theory (`chan_*`) remain strictly decoupled engines.
   - Neither engine mutates or injects assumptions into the other's structural detection.
   - Integration happens only through a read-only confluence evaluator (`work/wave_confluence.go`) and optional simultaneous chart overlay rendering.
3. **No Python Runtime / No Futures Proxy Fabrication**:
   - Zero Python, FastAPI, WebView, or sidecar services.
   - WaveDesk's `merge_overnight` futures-proxy substitution (`ES=F` for `SPY`, `NQ=F` for `QQQ`) is **explicitly omitted**. Real Longbridge Hub / Yahoo / exchange data is used directly; missing intervals or insufficient history surface explicit degradation or insufficient-data diagnostics.
4. **Strict Zero-Lookahead Causality**:
   - Every bar and structural primitive carries explicit time semantics: `EventTime`, `BarCloseTime`, `ConfirmedAt`, `AvailableSince`, and `AsOf`.
   - Forming/unclosed bars never change Wilder ATR state, never confirm pivots, and never advance or invalidate frozen snapshots.
5. **Minimal-Invasive Hook Points in Upstream OpenBar**:
   - Reuse existing `indKinds`, `series`, `cell`, `sharedFeed`, `a.barFeed`, `replayState`, `lang.T`/`lang.F`, `testApp()`/`ui.Tester`, and `tools/licenses.go`.

---

## 3. Source Review Findings

### 3.1 WaveDesk Defects & Intentional Divergences Identified

1. **Empty `hour_prices` IndexError (`backend/engine.py:39`)**:
   - In `crossed()`, when `level in HOURLY_LEVELS` and `len(bound.effective_from) == 10`, WaveDesk accesses `market.hour_prices.index[0][:10]` without checking if `hour_prices` is empty.
   - **Go Fix**: Guard `len(market.HourPrices) > 0` explicitly before reading the first hourly timestamp.
2. **Hardcoded ATR Length (`backend/pivots.py:55`, `backend/engine.py:110`, `backend/subdivision.py:228`)**:
   - `wilder_atr()` defaults to `length=14`, and `detect()` calls `wilder_atr(bars)` without forwarding configurable ATR length.
   - **Go Fix**: Thread `cfg.ATRLength` cleanly through `WilderATR`, `Detect`, `NestedLayers`, and `Analyze`.
3. **JS Settings Form Bug (`frontend/app.js:1065`)**:
   - `k4h` and `k1h` were omitted from the `Number(...)` cast loop on form submit.
   - **Go Fix**: Typed Go `wavePrefs` and indicator `paramDef` entries validate and parse all 6 degree factors uniformly.
4. **Futures Overnight Proxy (`backend/providers/yahoo.py:35-59`)**:
   - WaveDesk maps `ES=F`/`NQ=F` hourly bars into `SPY`/`QQQ` overnight gaps.
   - **Go Divergence (By Design)**: Explicitly omitted. OpenBar uses real Longbridge Hub US overnight/ETH or explicit Yahoo ETH bars and reports missing bars as insufficient/degraded rather than fabricating bars.
5. **Untested / Out-of-Scope Wave Forms**:
   - Ending/leading diagonals, triangles, and complex W-X-Y / W-X-Y-X-Z corrections are **not** claimed as supported, matching WaveDesk's actual 1–5 impulse and A–B–C correction rules.
6. **Non-Standard ETF 3% Overlap Rule**:
   - WaveDesk permits up to `0.03 * |W1|` overlap of Wave 4 into Wave 1 territory when `allow_etf_overlap` is enabled on ETFs (`SPY`/`QQQ`/`SOXX` or `AssetType == "ETF"`).
   - Preserved behind explicit `AllowETFOverlap` configuration and documented clearly in UI & docs as non-standard Elliott Wave tolerance.

### 3.2 OpenBar Integration Architecture

- **`work/indicator.go`**: `indKinds` registers `waveIndicator` (`key: "wave"`) and `autoFibIndicator` (`key: "autofib"`) under `"趋势"`. `series` stores `*waveSeriesState` (`s.wave`), bypassed from generic Pine/OHLC plot loop via `k.key == "wave" || k.key == "autofib"`.
- **`work/cell.go`**: Per-chart UI state (`waveDegree`, `waveScenarioHidden [3]bool`) lives on `cell` so multi-chart layouts stay isolated.
- **`work/pane.go`**:
  - `seriesFor(ind)` forces raw OHLC closed bars (`a.bars` via `splitChanBars`) regardless of Heikin Ashi / Renko chart display mode.
  - Runs synchronous single-level local analysis immediately for zero-lag display, then dispatches async 6-degree MTF fetch/analysis via `waveDataManager` (`a.spawn` -> `a.post` guarded by `cell.gen`).
  - `drawOverlays` invokes `drawWave` and `drawAutoFib` (guarding index-based lines when `a.set.Chart.Type == "renko"`).
- **`work/draw.go` + `work/script_draw.go`**: Expose fractional index mapper / `xf` on `canvas` so Wave future scenario projections (`points` on future trading slots beyond `len(bars)-1`) map cleanly into future X space.
- **`work/chan_plan_draw.go` + `work/vpvr.go`**: Right-side region avoidance (`chartRightOverlayRegions`) prevents severe occlusion between Wave/AutoFib right tags, Chan callouts, VPVR histograms, and paper position pills.
- **`work/watchlist.go`**: Right detail panel renders `watchWaveDetail` cleanly when `wave` or `autofib` is active, with a segmented switcher when both `chan` and `wave` are present so existing Quote/News/Chan layouts and tests remain intact.
- **`work/replay.go` / `work/replay_steps.go`**: Replay truncates `a.bars`; `waveDataManager` and `waveSnapshot` isolate replay state strictly in-memory (`series.wave.replay`), resetting on rewind and enforcing `AsOf = replayCutoffTime`.
- **`work/pine/`**: `pine.Env` carries optional `*wave.Config`; `pine.Machine` caches causal `[]wave.BarWaveState` once per `Run()` (with `savedAt` rollback support) and exposes `wave.*` read-only series built-ins.

---

## 4. Core Data Semantics & Causality

Every timestamped artifact tracks five explicit time fields (stored in Unix milliseconds `int64`, with UTC/exchange string labels for calendar alignment):

| Field | Meaning |
| :--- | :--- |
| `EventTime` | Timestamp of the bar extreme where a swing high/low occurred. |
| `BarCloseTime` | Scheduled close timestamp of a bar (`CloseTime`). A bar enters closed-only ATR/pivot confirmation iff `BarCloseTime <= AsOf`. |
| `ConfirmedAt` | `BarCloseTime` of the closed bar whose ATR reversal distance confirmed the pivot (strictly `ConfirmedAt > EventTime` for closed-bar confirmation). |
| `AvailableSince` | Earliest instant a pivot, count, Fib ruler, or scenario can enter downstream consumption: `max(Pivot.ConfirmedTime, Parent.AvailableTime)` for child degrees. |
| `AsOf` | Evaluation cutoff timestamp (wall clock in live closed-bar mode, or replay cutoff in replay/backtest). Data with `BarCloseTime > AsOf` is strictly invisible. |

### Higher-Timeframe Aggregation Without Futures Leakage

- **Daily+ degrees (`3M`, `1M`, `1W`, `1D`)**: Resampled strictly from closed daily bars under exchange calendar (`XNYS`, `XSHG`, `XSHE`, `XHKG`, `CRYPTO`). A week/month/quarter bar is marked `IsForming = true` until its scheduled period-end trading session closes `<= AsOf`.
- **Intraday degrees (`4H`, `1H`)**: Loaded from independent intraday history. Under `AsOf < ObservedAt` (historical replay/snapshot), any 1H bar with `CloseTime > AsOf` and any incomplete 4H bucket or daily bar whose session close `> AsOf` is excluded before ATR/pivot computation.
- **No Futures Proxy**: Missing extended hours remain absent; `DataQuality` and UI warnings report actual coverage and omitted periods accurately.

---

## 5. Multi-Timeframe Cascade & Data Manager (`work/wave_data.go`)

- **Standard Degrees**: `3M -> 1M -> 1W -> 1D -> 4H -> 1H` (matching WaveDesk).
- **Latest-Wins & Unified Kernel (`V1.1 Remediation`)**:
  - `work/wave/full_series.go` (`EvaluateFullSeries`, `ProjectBarWaveState`) unifies Pine `wave.*` charts/alerts with Native `Analyze()` (`analyzeFromMarketBarsWithCounts`).
  - `work/wave/calendar_data.go` (`openbar-calendar-v4-authoritative`) bundles offline statutory/weather holiday & half-day schedules (`XNYS` 1998–2027, `XSHG`/`XSHE`/`XHKG` 2020–2026) and fails closed outside coverage or on unknown exchanges.
  - `work/wave_data.go` uses byte-weighted `O(1)` map+list LRUs (`barsLRU` 64/16MiB, `analysisLRU` 128/32MiB, `fullSeriesLRU` 32/32MiB), waiter-refcounted `sharedWaveContext`, and monotonic symbol epochs.
  - `work/wave_indicator.go` schedules requests via monotonic `requestSeq` + `pendingRequest` + `acceptWaveAnalysisResult`, persists user intent in `waveIndicatorConfig` (`SchemaVersion = 2`), enforces case-sensitive `chartWaveDegree`, and blocks child levels when parent status is `"invalidated"`/`"conflict"`/`"blocked"`.

---

## 6. Module Layout

```text
work/wave/
├── LICENSE.WaveDesk      # WaveDesk MIT notice & source commit
├── types.go              # Core structs, causal time fields, diagnostics
├── config.go             # Presets (fine/standard/macro), Config, Hash()
├── atr.go                # WilderATR batch + incremental ATRState
├── pivots.go             # Causal Detect + incremental PivotDetector
├── rules.go              # Impulse/Correction iron rules, candidates, boundaries
├── validation.go         # Crossed + CompletedLegsViolation (with empty guard)
├── calendar.go           # Exchange calendars (XNYS/XSHG/XHKG/24x7), NormalizeBars, MarketBars
├── subdivision.go        # NestedLayers, HistoricalGroup, LiveGroup, SkeletonFor
├── fibonacci.go          # LevelRuler, PullbackOrigin, ConfirmedCycles, BuildRuler
├── scenarios.go          # ReferenceAmplitude, 3 conditional scenarios & formatting
├── multitimeframe.go     # 6-TF cascade + experimental sub-hour extension
├── engine.go             # Top-level Analyze() + causal bar-by-bar EvaluateSeries()
├── engine_test.go        # Core ATR, pivot, rule tests (from WaveDesk test_engine.py)
├── calendar_test.go      # Exchange calendar, early close, DST, replay cutoff tests
├── scenarios_test.go     # Scenario & Fib tests (from WaveDesk test_scenarios.py)
├── causality_test.go     # Prefix invariance, replay equivalence, zero lookahead
├── parity_test.go        # Golden fixture parity verification vs WaveDesk Python
├── bench_test.go         # 1k..100k benchmarks
└── testdata/             # Offline golden JSON fixtures generated from WaveDesk

work/
├── wave_data.go          # MTF bar/analysis cache, singleflight, bounded workers
├── wave_indicator.go     # wave & autofib indKind registration, param mapping
├── wave_draw.go          # Chart rendering (waves, marks, bounds, Fib, scenarios)
├── wave_detail_view.go   # Native MyGo right-side multi-degree & scenario panel
├── wave_snapshot.go      # Frozen Wave analysis snapshots & persistence
├── wave_replay.go        # Replay isolation & causal stepping hooks
├── wave_confluence.go    # Independent Chan + Wave confluence module
└── pine/
    ├── wave.go           # OpenBar private wave.* Pine built-ins
    └── wave_test.go      # Pine wave.* causality, incremental & regression tests
```
