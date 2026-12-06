# Elliott Wave Engine — Performance Benchmarks & Optimization Report

## 1. Environment

| Parameter | Value |
| :--- | :--- |
| CPU | `Apple M5` (10 cores) |
| Memory | `32 GiB` (`34359738368` bytes) |
| OS / Arch | `darwin/arm64` |
| Go Toolchain | `go1.27.4 darwin/arm64` |
| Benchmark Command | `cd work && go test -run=^$ -bench=. -benchmem -benchtime=300ms ./wave` |

## 2. Targeted Optimizations (Before vs After)

### 2.1 `MarketBars.PriceSlice` Binary Search (`work/wave/calendar.go`)

Replacing linear chronological scans over `m.Daily` and `m.HourPrices` with `sort.Search` upper/lower bounds (preserving the exact `subset.iloc[1:]` skip for daily slices and `[lo:hi:hi]` append-safe zero-copy slicing for `HourPrices`):

| Benchmark | Before (ns/op) | After (ns/op) | Speedup | Before B/op (allocs) | After B/op (allocs) |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `PriceSlice/Daily_2500` | `25,946 ns` | `10,262 ns` | **`2.53x`** | `244,288 B` (`12`) | `81,920 B` (`1`) |
| `PriceSlice/Hourly_10000` | `89,624 ns` | `48.95 ns` | **`1,831x`** | `1,161,793 B` (`16`) | `0 B` (`0`) |

### 2.2 `EvaluateSeries` & `ReferenceAmplitude` O(N) Elimination (`work/wave/engine.go`, `work/wave/scenarios.go`)

Initial `BenchmarkEvaluateSeries` measurements revealed `O(N^2)` quadratic growth because each bar cloned all accumulated pivots via `Snapshot()` (`134.05 GB` allocated at `100,000` bars), re-evaluated `RootCandidates` when no pivot changed, and linearly scanned `pivots` in `ReferenceAmplitude`. Caching `RootCandidates`/Fib/Boundary across unchanging pivot counts, reading read-only `det.pivots` in-package, only stepping parent candidates on confirmed pivots, and scanning `pivots` in reverse in `ReferenceAmplitude` restored true `O(N)` scaling:

| Scale | Before (ns/op) | After (ns/op) | Speedup | Before B/op | After B/op |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `EvaluateSeries/1000` | `2,592,523 ns` (`2.59 ms`) | `376,645 ns` (`0.38 ms`) | **`6.88x`** | `17,726,275 B` | `1,129,816 B` |
| `EvaluateSeries/3000` | `14,467,915 ns` (`14.47 ms`) | `1,155,843 ns` (`1.16 ms`) | **`12.52x`** | `117,462,538 B` | `3,442,004 B` |
| `EvaluateSeries/10000` | `100,145,722 ns` (`100.15 ms`) | `3,928,443 ns` (`3.93 ms`) | **`25.49x`** | `1,154,235,333 B` | `11,600,049 B` |
| `EvaluateSeries/100000` | `7,221,874,125 ns` (`7.22 s`) | `38,729,500 ns` (`38.73 ms`) | **`186.47x`** | `134,054,377,832 B` (`134 GB`) | `118,840,992 B` (`118.8 MB`) |

## 3. Full Core Benchmarks (`1,000` – `100,000` Bars)

| Benchmark | `1,000` bars | `3,000` bars | `10,000` bars | `100,000` bars |
| :--- | ---: | ---: | ---: | ---: |
| `WilderATR` | `16,195 ns` (`54.7 KB`, `6 allocs`) | `44,462 ns` (`109.3 KB`, `10 allocs`) | `167,304 ns` (`436.9 KB`, `34 allocs`) | `1.996 ms` (`3.50 MB`, `258 allocs`) |
| `DetectPivots` | `39,896 ns` (`136.9 KB`, `1318 allocs`) | `123,716 ns` (`381.6 KB`, `3969 allocs`) | `453,320 ns` (`1.30 MB`, `13246 allocs`) | `4.943 ms` (`15.12 MB`, `132504 allocs`) |
| `PivotDetectorIncremental` | `51,021 ns` (`150.6 KB`, `1323 allocs`) | `152,637 ns` (`417.2 KB`, `3974 allocs`) | `571,666 ns` (`1.40 MB`, `13251 allocs`) | `5.631 ms` (`16.16 MB`, `132509 allocs`) |
| `EvaluateSeries` | `376.6 µs` (`1.13 MB`, `9405 allocs`) | `1.156 ms` (`3.44 MB`, `29020 allocs`) | `3.928 ms` (`11.60 MB`, `97668 allocs`) | `38.73 ms` (`118.84 MB`, `980243 allocs`) |
| `AnalyzeMultiTimeframe` (6 TF) | `5.064 ms` (`10.28 MB`, `46489 allocs`) | `8.861 ms` (`20.40 MB`, `85792 allocs`) | `23.07 ms` (`54.91 MB`, `208428 allocs`) | — |

Key takeaway: Full 6-degree top-down multi-timeframe wave cascade (`3M -> 1M -> 1W -> 1D -> 4H -> 1H`) completes in **5.1–23.1 ms** (1k–10k daily bars + hourly), and Pine `wave.*` series evaluation handles **100,000 bars in 38.7 ms**, well below a single 16 ms UI frame on interactive chart sizes (1k–3k bars).

## 4. Concurrency, Caching & Race Detector Stress Suite

Verified with Go race detector (`go test -race -count=1`):

- `work/wave_perf_test.go`:
  - `TestWavePerfMultiChartConcurrentFetch`: 24 concurrent chart goroutines deduplicated into 2 upstream singleflight calls (1 per key), zero `Stream` leaks.
  - `TestWavePerfRapidSwitchCancellation`: fast context timeout & generation bump (`waveReplayGen`) safely drop stale async callbacks.
  - `TestWavePerfDataRevisionAndSymbolInvalidation`: `ComputeDataRevision` invalidates revised data without stale cache hits; `invalidateSymbol` scopes eviction cleanly.
  - `TestWavePerfNetworkFailureAndRecovery`: upstream failures record cooldown without poisoning `barsLRU` and recover cleanly once healthy.
  - `TestWavePerfBoundedLRUUnderLoad`: inserting 300 distinct symbols strictly enforces `barsLRU <= 64` and `analysisLRU <= 128`.
- Packages verified under `-race`: `./wave`, `./pine`, `./market`, plus root `TestWaveDataManager|TestWavePerf`.
