# Elliott Wave V1.1 Remediation Design

## Goal

Make the existing Elliott Wave analysis causal and reproducible across native charts, Pine, and replay, while preserving unrelated OpenBar behavior. No new user-facing feature is in scope.

## Baseline and isolation

- Target branch: `feat/chan-chart-overlay`.
- Review baseline and fetched remote head: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2`.
- Work branch: `fix/wave-engine-correctness` in a separate Git worktree.
- The original worktree has pre-existing user changes and remains untouched.

## Design constraints

1. Build behavior-level failing reproducers before each correction.
2. Fix the earliest incorrect decision with the smallest safe change.
3. Preserve existing APIs and unrelated chart, Chan, market, news, paper trading, and Pine behavior.
4. Causality and same-input parity take precedence over benchmark preservation.
5. Keep unavailable temporal/calendar certainty explicit and fail closed.
6. Never treat partial or unverified evidence as acceptance.

## Target data flow

```text
Market bars + source metadata
        -> temporal/calendar normalization
        -> immutable, revisioned multi-timeframe input snapshot
        -> causal analysis at explicit AsOf and scale mode
        -> latest-wins request scheduler
        -> versioned result with lifecycle and provenance
        -> native / Pine / replay adapters
```

This is a target contract, not a claim that every adapter can safely be unified in this pass. If a scope cannot be completed, document the precise gap and keep its gate PARTIAL or NOT VERIFIED. Pine accepts precomputed Full states only when their bar-open timeline aligns; its existing incremental calculation is identified as Local through `wave.mode()`.

## Work sequencing

R00 records branch/baseline and reproduces claims. R01 and R02 are release-blocking and precede broader adapters. R03-R07 follow where their data contracts intersect. R08-R10 and confirmed R11 items follow as isolated units. R12 runs only against the final diff and records actual platform/test evidence.
