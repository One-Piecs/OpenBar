# Cache and Concurrency Report

## R02 scheduler

The scheduler keeps one active request and replaces its pending request with the newest input. Request context is copied on the UI thread. Completion rejects stale generations, replay context, request IDs, and input epochs. Only an accepted success can write the analysis cache or update a snapshot. Errors from stale work cannot replace current state. A current error permits a later retry.

## R03 cache identity

Bar revisions are event-driven from `addBars` and older-history insertion. The chart revision participates in the sync key. Changes to daily or hourly bars invalidate the corresponding bar cache plus dependent analysis entries. Cache lookup waits until the complete MTF bar inputs are available; its identity contains a digest of daily and hourly OHLCV/time/session/source and the associated market, calendar version, source type, session, adjustment, config, algorithm, requested scale, AsOf, and replay context.

Invalidation increments a per-symbol epoch. In-flight bar responses compare the captured epoch before caching. Analysis requests carry that epoch, and result acceptance checks it again before state, cache, or snapshot changes.

## Verification

Deterministic queue/barrier tests cover pending latest work, stale success/error rejection, config and bar revision, replay and symbol changes, fetch failure recovery, snapshot gating, MTF refresh without chart-bar updates, and invalidation during a blocked fetch. Relevant race checks passed in the current worktree.

## Known gaps

The LRU still uses a slice-based recency list and has capacity-based rather than byte-based limits. Cooldown TTL/bounds and shared-caller cancellation are not yet addressed. Source identity is the selected Go feed implementation type; provider endpoint/account revisions are not represented. These keep R08 and part of R03 PARTIAL.
