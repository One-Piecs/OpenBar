# Elliott Wave V1.1 Remediation Architecture & Design (`DESIGN.md`)

## 1. Scope & Isolation

- **Worktree / Branch**: `fix/wave-engine-correctness` in `/Volumes/workspace/playground/stock/OpenBar-wave-remediation`
- **Baseline Reference**: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2`
- **WaveDesk Upstream Reference**: `824e95695460d845076d3a03347478ac62a3ce8e`
- **Main Repository Protection**: Primary checkout (`/Volumes/workspace/playground/stock/OpenBar`) untouched; no `merge`, `force-push`, or `release` performed.

## 2. Unified Causal Architecture (Post-Remediation)

```text
Market Feeds (Binance / Longbridge Hub / Eastmoney / Tencent / Yahoo / Replay)
        │
        ▼
Authoritative Offline Exchange Calendar & Time Semantics (work/wave/calendar_data.go, calendar.go)
   ├─ CalendarVersion = "openbar-calendar-v4-authoritative"
   ├─ XNYS (1998–2027), XSHG/XSHE/XHKG (2020–2026), 24/7; fail closed outside coverage / unknown exchange
   └─ Unified ResolveBarCloseTimeForSession (RTH / ETH 04:00–20:00 / overnight 20:00–04:00 / half-days / CN-HK breaks)
        │
        ▼
Pre-AsOf Causal Filtering & Input Normalization (NormalizeBars -> DataQuality & ComputeDataRevisionAll)
        │
        ▼
Byte-Weighted Bounded LRU & Shared Context Singleflight (work/wave_data.go)
   ├─ barsLRU (64 / 16 MiB), analysisLRU (128 / 32 MiB), fullSeriesLRU (32 / 32 MiB)
   ├─ Per-symbol bounded monotonic epoch barrier (max 512 entries) & waiter-refcounted sharedWaveContext
   └─ Full context identity: Symbol + Interval + Session + Adjustment + DataSource + CalendarVer + AlgoVer + ConfigHash + DataRev + ReplayAt
        │
        ▼
Latest-Wins Async Scheduler (work/wave_indicator.go)
   ├─ Monotonic requestSeq -> latestRequestID + immutable waveAnalysisRequest snapshot
   └─ Single UI-thread commit gate acceptWaveAnalysisResult (gen, replayGen, reqID, epoch, cfgHash, dataRev, detached)
        │
        ▼
Unified Causal Wave Core (work/wave/, AlgorithmVersion = "wave-v5-unified-causal")
   ├─ Causal ScaleAuto prefix tracks (scale_used, scale_transition_from, scale_transition_at)
   ├─ Parent-invalidated/conflict propagation -> child status = "blocked"
   ├─ EvaluateFullSeries + ProjectBarWaveState sharing analyzeFromMarketBarsWithCounts with Analyze()
   └─ Preserves all 8 WaveDesk Linear golden fixtures (tested to 1e-6 field parity)
        │
        ├────────────────────┬────────────────────┬────────────────────┐
        ▼                    ▼                    ▼                    ▼
  Native MyGo UI      Pine Script v5/v6     Replay & Snapshot      Chan + Wave
  (waveLocalFallback  (UsesWave + full      (DataProvenance +      Confluence
   non-breach pick,    fail-closed unless    confirmed-only,       (AsOf/Symbol/
   case-sensitive      aligned FullStates    Ambiguous on same-bar Confirmed Fib gate
   chartWaveDegree,    injected cleanly)     breach+target, seq    + frame cache)
   4-layer config)                           guarded disk write)
```

## 3. Non-Negotiable Core Principles Enforced

1. **Same Input / Same `AsOf` / Same Config / Same Version => Same Output**: Eliminated divergent Full-vs-Pine core paths via `EvaluateFullSeries` + `ProjectBarWaveState`.
2. **Fail Closed on Temporal / Calendar Ambiguity**: Unknown markets (`LookupCalendar`), unresolved historical hourly closes before `AsOf`, missing Pine Full contexts (`"unavailable"`), and disabled sub-hour charts return explicit unavailable/unsupported states rather than silently inheriting `XNYS`, `1H`, or local approximations.
3. **Confirmed vs Provisional Separation**: `newWaveSnapshot` freezes confirmed `"active"` setups only (`row.Status == "active"`); `"provisional"`, `"conflict"`, `"invalidated"`, and `"blocked"` states never create active snapshots or leak legacy targets (`ProjectBarWaveState` zeros `Target1..3` on `"invalidated"`/`"conflict"`).
4. **Correctness Before Microbenchmarks**: `ScaleAuto` uses dual causal prefix tracks in `EvaluateSeries` and completed sessions in `Analyze`; all 8 WaveDesk linear golden fixtures remain exact (`1e-6`).
