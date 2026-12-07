# Elliott Wave Remediation Benchmark Report (`BENCHMARK.md`)

**Environment**: `Apple M5` (`arm64`, 10 cores) · macOS (`darwin/arm64`) · Go `go1.27.4 darwin/arm64`
**Baseline Commit**: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2` · **HEAD Benchmark Commit**: `e238a1a`
**Measurement Method**: Same hardware, same Go toolchain, identical flags (`-benchtime=500ms -benchmem`) executed sequentially at baseline (detached worktree) vs `HEAD`.

## 1. Before vs After Comparison (`./wave`, `-benchtime=500ms`)

| Benchmark | Baseline `1fee4de` ns/op | Baseline Alloc | HEAD `e238a1a` ns/op | HEAD Alloc | Delta & Architectural Reason |
| :--- | ---: | ---: | ---: | ---: | :--- |
| `WilderATR/1000` | `16,144 ns` | `54,656 B` (`6`) | `15,884 ns` | `54,656 B` (`6`) | `-1.6%` (parity preserved) |
| `WilderATR/3000` | `46,215 ns` | `109,264 B` (`10`) | `48,239 ns` | `109,264 B` (`10`) | `+4.4%` noise band |
| `WilderATR/10000` | `178,011 ns` | `436,913 B` (`34`) | `212,524 ns` | `436,914 B` (`34`) | `+19.4%` (`log` / `ValidClose` checks) |
| `WilderATR/100000` | `2,037,932 ns` | `3,495,285 B` (`258`) | `2,221,866 ns` | `3,495,317 B` (`258`) | `+9.0%` (`~2.22 ms` for 100k bars) |
| `DetectPivots/1000` | `40,917 ns` | `136,864 B` (`1,318`) | `41,232 ns` | `136,864 B` (`1,318`) | `+0.8%` |
| `DetectPivots/3000` | `127,070 ns` | `381,633 B` (`3,969`) | `134,263 ns` | `381,633 B` (`3,969`) | `+5.7%` |
| `DetectPivots/10000` | `463,787 ns` | `1,295,666 B` (`13,246`) | `494,844 ns` | `1,295,666 B` (`13,246`) | `+6.7%` |
| `DetectPivots/100000` | `4,937,435 ns` | `15.12 MB` (`132,504`) | `5,011,970 ns` | `15.12 MB` (`132,504`) | `+1.5%` |
| `PivotDetectorIncremental/1000` | `52,359 ns` | `150,576 B` (`1,323`) | `51,717 ns` | `150,576 B` (`1,323`) | `-1.2%` |
| `PivotDetectorIncremental/10000` | `579,000 ns` | `1,404,995 B` (`13,251`) | `579,038 ns` | `1,404,997 B` (`13,251`) | `0.0%` |
| `PivotDetectorIncremental/100000` | `5,429,295 ns` | `16.16 MB` (`132,509`) | `5,481,015 ns` | `16.16 MB` (`132,509`) | `+1.0%` |
| `EvaluateSeries/1000` (`ScaleAuto`) | `380,218 ns` | `1.13 MB` (`9,405`) | `458,066 ns` | `1.20 MB` (`9,504`) | **Intentional causal cost**: eliminates R01 lookahead by running dual Linear+Log causal prefix tracks |
| `EvaluateSeries/3000` (`ScaleAuto`) | `1,173,671 ns` | `3.44 MB` (`29,020`) | `1,790,061 ns` | `3.63 MB` (`29,319`) | Dual causal tracks + sticky invalidation state |
| `EvaluateSeries/10000` (`ScaleAuto`) | `3,862,082 ns` | `11.60 MB` (`97,668`) | `10,104,526 ns` | `12.26 MB` (`98,667`) | Dual causal tracks (10k bars still ~10.1 ms) |
| `EvaluateSeries/100000` (`ScaleAuto`) | `38,387,554 ns` | `118.84 MB` (`980,243`) | `655,374,500 ns` | `125.40 MB` (`990,242`) | Dual-track causal selection (`ScaleAuto`) + transition scan vs buggy single-pass baseline |
| `AnalyzeMultiTimeframe/1000` | `5,008,730 ns` | `10.28 MB` (`46,490`) | `6,979,682 ns` | `11.35 MB` (`82,982`) | Authoritative calendar holiday lookup + pre-`AsOf` filtering |
| `AnalyzeMultiTimeframe/3000` | `8,823,244 ns` | `20.40 MB` (`85,793`) | `12,969,235 ns` | `23.12 MB` (`155,251`) | `+47%` (`12.97 ms` total for full 6-TF) |
| `AnalyzeMultiTimeframe/10000` | `22,871,396 ns` | `54.91 MB` (`208,428`) | `24,221,814 ns` | `40.88 MB` (`283,037`) | **`+5.9%` time, `-25.5%` memory** |
| `PriceSlice/Daily_2500` | `10,298 ns` | `81,920 B` (`1`) | `9,934 ns` | `81,920 B` (`1`) | `-3.5%` |
| `PriceSlice/Hourly_10000` | `48.69 ns` | `0 B` (`0`) | `48.95 ns` | `0 B` (`0`) | Zero-alloc binary search preserved |

**Honest Performance Note (R01 / R05 Correctness vs Microbenchmark)**: Baseline `1fee4de` `EvaluateSeries/100000` was faster (`38.39 ms`) because `ScaleAuto` illegally scanned future prices once upfront. Running honest dual causal tracks (`Linear` + `Log` with incremental `autoScaleSpan`) costs `655 ms` at `100,000` bars and `10.1 ms` at `10,000` bars; explicit `ScaleLinear`/`ScaleLog` remains single-track, and unified `EvaluateFullSeries500` runs in **`31.28 ms`** with prefix change skipping (`164.2 ms -> 59.7 ms -> 31.28 ms` after optimizing `higherOrder` dirty tracking).

## 2. New Remediation Scenarios (`HEAD e238a1a`)

| Scenario (`./wave` & `.`) | Measured Result | Memory / Alloc | Notes |
| :--- | ---: | ---: | :--- |
| `BenchmarkAutoScaleSwitch/10000` | `9.63 ms/op` | `17.62 MB` (`134,380`) | `ScaleAuto -> ScaleLog` causal switch on >20x span |
| `BenchmarkAutoScaleSwitch/100000` | `366.41 ms/op` | `177.35 MB` (`1,347,153`) | Zero future leakage across 100k bars |
| `BenchmarkEvaluateFullSeries500/Daily_500` | **`31.28 ms/op`** | `93.13 MB` (`313,105`) | Unified `Analyze()` kernel across 500 daily bars |
| `BenchmarkNormalizeBars` (5,000 bars + dups) | `356.7 µs/op` | `983.2 KB` (`5`) | Dedupe + sort + OHLCV validation |
| `BenchmarkCalendarResolveCloseTime` (4 mkts) | `1,627 ns/op` | `168 B` (`14`) | XNYS RTH/ETH + XSHG + XHKG |
| `BenchmarkReplayStepByStep` (20 step-by-step) | `42.27 ms/op` | `70.82 MB` (`488,675`) | ~2.11 ms per `Analyze(AsOf)` replay step |
| `BenchmarkWaveHighFreqTickUpdate` | `5,946 ns/op` | `4,781 B` (`195`) | Live tick revision + analysis LRU lookup |
| `BenchmarkWaveMultiChartLayout/1_charts` | `74.33 ns/op` | `0 B` (`0`) | **`100.0%` hit_pct**, `0.0000001 upstream/op` |
| `BenchmarkWaveMultiChartLayout/4_charts` | `333.6 ns/op` | `0 B` (`0`) | **`100.0%` hit_pct**, `0.0000011 upstream/op` |
| `BenchmarkWaveMultiChartLayout/8_charts` | `667.9 ns/op` | `0 B` (`0`) | **`100.0%` hit_pct**, `0.0000047 upstream/op` |
| `BenchmarkWaveCacheStress10K` | **`97.17 ns/op`** | `160 B` (`2`) | O(1) map+list weighted LRU under 10,000 keys |
| `BenchmarkWaveRapidSwitch` | `175.2 µs/op` | `318.2 KB` (`3,686`) | `1.000 stale_drops/op` (stale reqID cleanly rejected) |
| `BenchmarkWaveConfluenceColdVsCached/Cold` | `5,068 ns/op` | `23.76 KB` (`28`) | Cold ADX14 + 10 evidence factors |
| `BenchmarkWaveConfluenceColdVsCached/CachedKeyCheck` | **`1.63 ns/op`** | **`0 B` (`0`)** | UI paint-frame cache bypasses per-frame ADX14 recompute |

## 3. Latency Percentiles, Heap, GC, Cancellation & Hit Rate (`TestWavePerfMetricsReport`)

Measured verbatim via `cd work && rtk bypass go test -v -count=1 -run '^TestWavePerfMetricsReport$' .`:
- **Local Fallback Latency (80 incremental windows)**: **`P50 = 2.231 ms`** · **`P95 = 2.373 ms`** · **`P99 = 2.679 ms`**
- **Memory & GC under 10,000-key Weighted LRU Pressure**: **`HeapInuse = 4.11 MiB`**, **`Peak Sys = 23.37 MiB`**, `GC cycles = 86`
- **Cancellation & Singleflight Dedupe**: **`6 / 12` cancelled callers** dropped cleanly without aborting remaining live callers; **8-pane layout reads: `80 / 80` (`100%` hit after `5` upstream calls)**.
