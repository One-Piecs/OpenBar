# Explicit V3 cache-only consumer (first live-ingestion stage)

The independent `work/market/v3feed` package targets Hub v3 commit
942c24d2cd594e7ce4aa6d3a8d979aa840b91b91. It is not installed into the default
market.Feed selector. The caller supplies a canonical US/HK symbol, 1m regular
raw (adjustment=none) dataset, explicit source/scope/basis and fixed half-open
range (at most 31 days), HTTP loopback IP/port and bearer token. No settings,
provider ownership, automatic subscriptions, refresh, repairs or fallback.

Load reads /v3/snapshot at a consistent pin, at most 64 pages and 10000 bars
(configurable lower bound); Poll reads a single /v3/revisions page. Validate
dataset hash, database identity, exact decimal int64 IDs, ordered events,
per-bar revision continuity and decimal prices before returning a complete
replacement. Global event IDs may be nonconsecutive. Out-of-range events
advance the cursor without invalidating the range; any in-range observation
or revision conservatively invalidates the whole derived analysis. Preserve
exact decimal prices, int64 volume and nullable provider finality; no
float64 display conversion or inferred coverage. HTTP 409 explicitly requires
resnapshot; the caller must replace its whole checkpoint and invalidate analysis.

Caller must serialize adoption and persist rows+cursor together before reuse.
This stage does not implement disk persistence, polling scheduler, WebSocket,
normal chart integration, forward-factor projection or analysis recomputation.
It does not establish original event-time availability or causal signal replay.
Tests use only synthetic local httptest traffic; no real provider quota.
Full CI required; macOS not part of the requested acceptance gate.
