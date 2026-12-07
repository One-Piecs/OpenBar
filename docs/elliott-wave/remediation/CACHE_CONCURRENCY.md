# Cache, Concurrency & Resource Lifecycle Report (`CACHE_CONCURRENCY.md`)

**Commits**: `3d28e0b`, `be17e24`, `652e00d`, `eafc461`, `fe9f1be`, `796efb3` · **Status**: **PASS**

## 1. Latest-Wins Async Scheduler (`work/wave_indicator.go`)

- Every state change assigns a monotonic `requestSeq` (`latestRequestID`) and snapshots an immutable `waveAnalysisRequest` on the UI thread (eliminating direct worker reads of `a.interval`).
- Only one active background request runs per chart series, while any newer request replaces `pendingRequest` (never overwritten-then-dropped while `busy`).
- `a.on(cell, ...)` validates liveness (`cell`, `detached`); `acceptWaveAnalysisResult` validates `RequestID == latestRequestID`, `ChartGeneration == a.gen`, `ReplayGeneration == a.waveReplayGen`, `ConfigHash`, `DataRev`, and epoch before writing UI state, `analysisLRU`, or `waveSnapshot`.
- Stale completions transition cleanly to localized `"波浪结果已过期"` (`"Wave result stale"`); recoverable fetch errors clear `syncKey` for immediate retry.

## 2. Byte-Weighted Bounded LRUs & Singleflight Lifecycle (`work/wave_data.go`)

| Cache / Structure | Entry Cap | Byte Budget | Key Dimensions & Eviction |
| :--- | ---: | ---: | :--- |
| `barsLRU` (`O(1)` map+list) | `64` | `16 MiB` | `(Symbol, Interval, Session, Adjustment, End)` + entry `fetchedAt`; weighs `RawBar` slices |
| `analysisLRU` (`O(1)` map+list) | `128` | `32 MiB` | `(Symbol, Market, Interval, Session, Adj, DataSource, CalVer, AlgoVer, ConfigHash, RequestedScale, EffectiveScale, DataRev, ReplayAt)` |
| `fullSeriesLRU` (`O(1)` map+list) | `32` | `32 MiB` | `(Symbol, Market, Interval, Session, Adj, DataSource, CalVer, AlgoVer, ConfigHash, DataRev, ReplayAt, ChartLen, LastClosed, Ext)` |
| `failures` backoff LRU | `128` | entry-capped | Records completion-time failure TTL (`2s`), covering `DeadlineExceeded` (skipping only explicit `context.Canceled`) |
| `epochs` barrier map | `512` | entry-capped | Monotonic `epochSeq` pruning; invalidates in-flight fetches & analyses via `invalidateSymbol`/`invalidateAll` |

- **Waiter-Refcounted `sharedWaveContext`**: Shared upstream fetches root on `m.ctx` (not the first caller's context), increment `waiters`, and cancel the upstream context *only* when all waiters leave or `m.close()` runs. Coalescing verifies `call.epoch == currentEpoch`; `invalidateSymbol` / `invalidateAll` detaches stale inflight entries cleanly.
- **Shutdown & Panic Guards**: `fetchAndCacheBars` recovers panics and guards `feed == nil` / `ctx.Err()`; `m.close()` wires into `deleteIndicator`, `application.park()`, and `application.close()`; `snapshotWriteCoord` sequences async snapshot disk writes (`nextSeq`/`wroteSeq`) and joins `waitSnapshotWrites` on `application.close()`.

## 3. Concurrency, Stress & Memory Verification

- `go test -race -count=1 ./wave ./pine ./lang ./market ./signalbot`: **317 passed, 0 races**.
- `go test -race -count=1 -run '^TestWave|TestEnglishShowsNoChinese|TestLicensesHaveEveryModule' .`: **94 passed, 0 races**.
- `TestWaveLRU10000KeysMemoryBound` + `TestWavePerfMetricsReport`: inserting **10,000** distinct keys keeps live heap controlled at **`4.11 MiB` (`peak_sys_mib=23.37`)**, `barsLRU <= 64`, `analysisLRU <= 128`, `0` panics across `nil` feed/panic recovery, and `100%` L1 hit ratio across repeated 8-pane reads (`pane_reads=80/80`).
