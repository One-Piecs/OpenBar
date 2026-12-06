# Elliott Wave V1.1 Remediation Tasks

Status vocabulary: `TODO`, `IN PROGRESS`, `PASS`, `FAIL`, `PARTIAL`, `NOT VERIFIED`.

## R00 Baseline and reproduction

- [x] Fetch latest target branch and compare to requested baseline: same commit `1fee4de`.
- [x] Create isolated `fix/wave-engine-correctness` worktree.
- [ ] Record tree, Go/toolchain, licenses and project checks.
- [ ] Reproduce each reported issue or mark the claim not reproduced with evidence.

## Correctness sequence

- [x] R01 ScaleAuto causality. Added failing reproducers, causal dual tracks, completed-session AsOf selection, transition metadata, and tests for prefix/mutation/AsOf/threshold/forming-bar/frozen-state/Pine. Targeted wave/Pine tests pass.
- [x] R02 Latest-wins scheduling. Added deterministic queued-worker tests for pending requests, stale success/error rejection, config/bar/replay/symbol changes, snapshot gate, error retry, and visible analysis state. Targeted tests and full `go test ./...` pass; targeted Race Detector remains pending.
- [x] R03 MTF revision/cache identity. Baseline repro confirmed history revision miss. Added chart event revision, MTF timeframe invalidation/epoch checks, and complete daily/hourly/source/calendar/session/adjustment/AsOf cache identity. Targeted tests pass; platform and full suite reruns remain pending.
- [x] R04 Time semantics. Reproduced fixed-span close errors, introduced `ResolveBarCloseTime`, routed native/Pine conversions through it, preserved replay ObservedAt, dropped unknown-close replay bars, and kept weekly/monthly chart inputs at their native degree. Targeted and full suite pass; full authoritative holiday coverage remains R07.
- [ ] R05 Native/Pine parity (PARTIAL, blocking). Same-input probe reproduced native/Pine phase and lifecycle divergence. Pine now labels Local/Full mode and rejects missing or timestamp-misaligned Full state; the native historical Full-state producer and exhaustive parity suite remain to be designed and implemented.
- [ ] R06 Preset precedence (PARTIAL). Fixed the reproduced Fine MinGap default override and verified Fine/Standard/Macro plus non-default override cases. The persisted indicator schema cannot distinguish a user explicitly choosing a value equal to the old generic default from an untouched default; migration/override-bit design remains.
- [ ] R07 Exchange calendars (PARTIAL). Unknown exchanges no longer inherit XNYS. Existing XNYS rules and CN/HK weekday/fixed-holiday logic are not authoritative complete calendars; offline exchange-sourced coverage and unknown-range policy remain to be implemented.
- [ ] R08 Resource lifecycle (PARTIAL). Replaced slice LRU with O(1) map+list, bounded success/failure metadata, added 10k-key/backoff tests, and made shared fetch cancellation waiter-aware. Targeted race tests pass. Cache byte weights, 10k-symbol/long-run memory, broad network pressure and app-close lifecycle evidence remain.
- [ ] R09 Golden parity. Audit fixtures and deepen assertions without asserting unsupported algorithm equivalence.
- [ ] R10 CI gates. Audit triggers and add only runnable, platform-appropriate gates.
- [ ] R11 Related source audit. Confirmed and fixed weekly/monthly bars routed as daily inputs; remaining lifecycle, snapshots, confluence, and complexity checks are still open.

## Final acceptance

- [ ] Re-run all repository tests, vet, targeted and race tests as supported.
- [ ] Run requested benchmark matrix only where meaningful; record same-environment limitations.
- [ ] Verify Windows and Darwin builds, marking unavailable platforms `NOT VERIFIED`.
- [ ] Complete reports and Q0-Q8 matrix with honest PASS/FAIL/PARTIAL/NOT VERIFIED status.
- [ ] Review diff, run deslop, commit each verifiable unit in Chinese.
- [ ] Confirm no merge or release was performed.
