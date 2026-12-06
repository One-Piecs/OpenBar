# Cache and Concurrency Report

## R02 scheduler

The scheduler keeps one active request and replaces its pending request with the newest input. Request context is copied on the UI thread. Completion rejects stale generations, replay context, request IDs, and input epochs. Only an accepted success can write the analysis cache or update a snapshot. Errors from stale work cannot replace current state. A current error permits a later retry.

## R03 cache identity

Bar revisions are event-driven from `addBars` and older-history insertion. The chart revision participates in the sync key. Changes to daily or hourly bars invalidate the corresponding bar cache plus dependent analysis entries. Cache lookup waits until the complete MTF bar inputs are available; its identity contains a digest of daily and hourly OHLCV/time/session/source and the associated market, calendar version, source type, session, adjustment, config, algorithm, requested scale, AsOf, and replay context.

Invalidation increments a per-symbol epoch. In-flight bar responses compare the captured epoch before caching. Analysis requests carry that epoch, and result acceptance checks it again before state, cache, or snapshot changes.

## Verification

Deterministic queue/barrier tests cover pending latest work, stale success/error rejection, config and bar revision, replay and symbol changes, fetch failure recovery, snapshot gating, MTF refresh without chart-bar updates, and invalidation during a blocked fetch. Relevant race checks passed in the current worktree.

The data manager now uses a map plus doubly-linked list for O(1) LRU access/update/delete/eviction. Success freshness and failure backoff are stored separately in bounded 128-entry LRUs. Failure backoff is two seconds; successful bar data retains the request-specific TTL. Shared fetches use a manager-owned 30-second context and waiter counts: one caller leaving does not cancel work needed by others, and all waiters leaving cancels upstream work. Invalidation epochs reject stale responses; a request invalidated while waiting returns an explicit error for the latest scheduler request to retry.

R08 checks passed in the current worktree: `go test -count=1 . -run 'TestWaveLRU|TestWaveFailureBackoff|TestWaveSharedFetch|TestWaveInvalidationDuringInflight|TestWaveDataManager'` and the same selection with `-race`. The stress cases include 10,000 distinct LRU insertions and 10,000 distinct failed symbols with bounded metadata.

## Known gaps

Cache capacities bound entry count, not retained byte weight; there is no memory budget or proven peak/RSS limit. The 10,000-key checks exercise metadata bounds, not sustained application RSS or all-caller network pressure under production feeds. Source identity is the selected Go feed implementation type; provider endpoint/account revisions are not represented. App-close/instrument-removal resource lifecycle is not fully exercised. These keep R08 and part of R03 PARTIAL.
