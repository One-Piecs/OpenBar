# Root Cause Analysis

## R01 — Auto scale lookahead (P0)

**Reproduced at baseline.** `Analyze` made a scale choice from raw daily bars after it had already built an AsOf-filtered `MarketBars`. `EvaluateSeries` chose one scale from the entire sequence before entering its causal per-bar loop. A future threshold crossing changed the current algorithm used for earlier timestamps.

**Correction.** Native analysis now considers completed sessions visible at AsOf. Series evaluation maintains Linear and Log trajectories and selects each output from an incremental visible-prefix price span. Forming bars cannot trigger their own scale change. Each state records effective scale and transition. Invalid bars fail closed at their own timestamp. The algorithm version changed to `wave-v2-causal-auto-scale`.

## R02 — Dropped and stale asynchronous work (P0)

**Reproduced at baseline.** While `busy`, `syncWaveSeries` wrote the new `syncKey` and returned. When the old worker completed, calling sync for the same latest bars hit the key equality return and launched no calculation. The worker also wrote cache entries before validating its UI generation; stale errors had a separate partial guard.

**Correction.** Each effective request receives a monotonic ID and immutable chart/replay/config/data context. One latest pending request is retained. A single commit gate validates request ID, chart generation, replay generation, and input epoch before updating result state or cache. Snapshot updates happen only after acceptance. Old errors are discarded. Current errors clear the sync key so the next cycle can retry. The view labels Loading, Stale, Ready, Degraded, or Error.

## R03 — Incomplete MTF revision identity (P1)

**Reproduced on detached baseline worktree.** `TestWaveBaselineHistoryRevisionRepro` modified an earlier bar's high while preserving bar count, final time, and final close. The second `syncWaveSeries` call returned at the sync-key equality check, leaving the local data revision unchanged.

**Correction.** Bar merge events increment a cheap chart revision when actual OHLCV content changes; no full history digest runs on each paint. Daily/hourly updates invalidate the affected input cache and dependent analysis cache. A per-symbol epoch prevents in-flight invalidated fetches and analyses from repopulating current state. The analysis cache key is formed only after complete daily/hourly inputs are available and includes their content digest plus market, calendar/version, source, session, adjustment, algorithm/config/scale, AsOf, and replay identity.

## Scope limits

These changes do not establish a complete authoritative CN/HK calendar, point-in-time corporate-action adjustment data, full Pine/native multi-timeframe parity, or correctness of every higher-timeframe close-time rule. Those remain explicit gates in the other remediation reports.
