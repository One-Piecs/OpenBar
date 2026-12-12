# M3 batch 11 — M3-06 acceptance audit: gate matrix, executed commands, open evidence

Baseline f220221 `fix(chan): match workspace tester dimensions to pinned MyGo API`; CI 48794578052 all three required jobs SUCCESS (Windows full application suite, Ubuntu complete CI, Cross-compile & Tools; both Preview jobs skipped). Frozen ZIP SHA256 17861ef1104c6c2bb9441c1d7b9b104580f8f66e6c527e9221502f6ab523b804 reverified by the planning session. Local toolchain for every number below: macOS arm64, go1.27.4 against go.mod 1.27.3, working tree clean except untracked scratch.

This batch adds no feature and changes no production code. It records what is actually proven, and it is deliberately unwilling to call a gate PASS on adjacent evidence. Frozen ACCEPTANCE numbering is authoritative: G3 is Replay and G4 is data reliability, so the replay and reliability evidence below is filed under those numbers rather than under the batch instruction's ordering.

## Commands actually executed for this record

| Command | Result |
| --- | --- |
| `go vet ./...` | clean |
| `go test -run '^$' ./...` | every test file compiles |
| `GOOS=windows GOARCH=amd64 go build ./...` | clean (full-repository cross build, not the narrower CI cross-compile) |
| `go test -count=1 ./lang` | 2 passed |
| `go test -count=1 ./...` | 1722 passed in 16 packages |
| `go test -race -count=1 -run '^TestChanAdvanced' .` | 63 passed |
| `go test -count=1 -run '^TestChanAdvancedWorkspace\|^TestEnglishShowsNoChinese' .` | 5 passed |

## Gate matrix

Verdicts are `PENDING` wherever the frozen gate asks for a proof that no current test or CI run produces. `PENDING` here never means a known failing test; it means the required evidence does not exist yet.

| Gate | Evidence that exists | Missing for PASS | Verdict |
| --- | --- | --- | --- |
| G2 causal correctness | core prefix proof, six BSP kinds, candidate isolation, trusted selector (`chanlun/bsp_causal_test.go`, `chan_advanced_draw_test.go`), plus `TestChanAdvancedAcceptanceRawWitness`: over two mirrored dense fixtures and every prefix from 3 to 360 it runs the real core, the real worker and the trusted selector, and checks that all **six confirmed kinds** (B1/B2/B3/S1/S2/S3, 215 markers each) reach the display, that each marker is byte-identical to a core `BSP`, that group buy/confirmed flags match type and status, that `index == offset + EndIndex` with the bar time equal to `EndAt`, that `KnownAt`/`ConfirmedAt` never exceed `AsOf`, that the four show-BSP/show-candidate combinations isolate confirmed from candidate exactly, that an endpoint outside the window is dropped instead of clamped, and that a marker is invisible before its causal availability | candidate witnesses for the six kinds: this fixture produces zero candidates, so candidate coverage is still unproven | PENDING |
| G3 Replay | forward/backward/exit, substep sealing, historical cache (`TestChanAdvancedReplayRawRepairAndCursor`, `TestChanAdvancedReplaySubstepExactClose`, `TestChanAdvancedLinkedRuntimeReplayCutoffCache`), plus `TestChanAdvancedAcceptanceReplayJumpAndLiveStores`: two rounds of jump to 80, step to 81, pick, jump back to 65, step to 66, exit; at every cursor the previous key is invisible before sync, the visible key carries `Replay`, the exact `Count`/`AsOf`, and its marshalled result is byte-identical to a cold `AnalyzeAdvanced` of the same prefix, Legacy consumers sit on the cursor bar, and both live-store files stay byte-identical including after exit | a live store adapter exercised directly instead of on-disk files, and the full substep/session matrix | PENDING |
| G4 data reliability | exact row seal, gap, revision, epoch, trading calendar (`TestChanAdvancedVerifiedSuffixAdmission`, `TestChanAdvancedSuffixRepairAndCalendarBoundaries`), plus `TestChanAdvancedAcceptanceRecoveryAndPriceRepair`: a dropped row degrades to the verified suffix at offset 70 instead of crossing the gap; 30 concurrent recovery requests coalesce into one; a history repair restores the rows; an old response cannot clear newer integrity evidence and an unrelated page cannot clear the missing timestamp; exact recovery reproduces the original visible result byte-for-byte and leaves the Legacy surface and both live stores untouched; a price revision hides the old result and then yields a new trusted key with a different fingerprint | delivery from a real provider, window shrink, and seals for non-vendor sources | PENDING |
| G5 multi-period | independent peer cache, crosshair cutoff, LoadedAt clipping, template switching (`TestChanAdvancedLinkedRuntime*`, `TestChanAdvancedPeerSnapshotClippingAndBound`) | full 1h/1d templates, overnight session permission, real adjustment and source switching | PENDING |
| G6 Legacy compatibility | parameter migration, structure equivalence, original cache isolation, save/restart (`TestChanDivergenceLabelsAndLegacyParams`, `TestChanUpgradeFromV017Settings`, `TestChanAdvancedTailDoesNotInvalidateLegacy`), plus `TestChanAdvancedAcceptanceLegacyByteIsolation`: 30 engine/momentum/template switches leave the first ten Legacy parameters, the marshalled Legacy surface (structure, bias, divergence signals, forecast, draft, snapshot, snapshot key, history, journal, plans, calibration, plan key, direction books) and both live-store files byte-identical, while Advanced visibility tracks the engine flag | fixed-clock equality against a recorded historical reference, and cross-run determinism of the journal/plan stores | PENDING |
| G7 load and async | job merging, cancellation, lifetime, race cases, plus `TestChanAdvancedAcceptanceQueueAndFeedLifetime` (both `cancel` and `delete`): 30 identical refreshes spawn no extra worker, a distinct idle key spawns exactly one, a 30-step crosshair burst keeps one active plus one latest pending whose key carries the requested cutoff, only the latest pending starts after completion, cancellation retires pending work and the cache, the delayed callback spawns nothing, and 30 consumer ticks keep worker/post counts fixed with an empty slot | live WS/subscription/history request counters against a real transport, and goroutine-level leak inspection | PENDING |
| G8 UI and coexistence | four pages, bilingual, offscreen HiDPI, Renko, VPVR, dock (`TestChanAdvancedWorkspace*`, `TestChanAdvancedDisplayOverlayOffscreen`, `TestEnglishShowsNoChinese`, `TestChanWorkspaceMonitorAcrossTabs`) | real macOS arm64 and Windows x64 build acceptance | PENDING |
| G9 performance and device | formal dedicated core run executed locally on a6ffa72 (see below): 144/144 sessions completed, 125 sessions strictly below 5 ms, 19 sessions over, 7 of 48 combinations failing, all of them `dense_consolidation` | the failing combinations must be brought under 5 ms, then the run repeated on the frozen primary device, then a same-machine Legacy comparison | **FAIL** |

G9 stays a blocking gate and it is now a measured failure, not a formality. `advancedP95Pass` rejects exactly 5 ms and accepts only strictly smaller values; `TestChanAdvancedP95` skips unless `CHAN_ADVANCED_P95_REPORT` and `CHAN_ADVANCED_P95_HOST_NOTES` are supplied, so the passing `TestChanAdvancedP95Harness` in CI is statistics-fixture evidence, not performance acceptance. Mean benchmark times on a shared runner must not be reported as a speedup or as a gate result.

## G9 formal core run, executed on a6ffa72

Command: `CHAN_ADVANCED_P95_REPORT=... CHAN_ADVANCED_P95_HOST_NOTES=... go test -count=1 -timeout 3600s -run '^TestChanAdvancedP95$' -v ./chanlun`, tracked tree clean, report JSON written by the test itself.

| Field | Value |
| --- | --- |
| Result | `go test` FAIL, `candle/chanlun` 422.4 s |
| Machine | Mac17,4, Apple M5, macOS 27.2, go1.27.4, GOMAXPROCS 10, CGO enabled |
| Shape | 2400 bars, 100 warmup and 1000 measured samples per session, 48 combinations x 3 sessions, limit 5 000 000 ns |
| Completed | `Complete: true`, 144/144 sessions, `FailedSessions: 19`, `FailedCombinations: 7` |
| P95 range | min 1.113 ms, max 13.508 ms |
| Per dataset | `trend` 48/48 sessions below 5 ms, `inclusion_alternation` 48/48, `dense_consolidation` 29/48 |

Failing combinations, all `dense_consolidation` with `ZoneMode=normal`, min/max session P95 in ms:

| Config | min | max |
| --- | --- | --- |
| old=true, momentum=peak | 6.45 | 13.51 |
| old=true, momentum=directional_area | 10.32 | 10.80 |
| old=false, momentum=slope | 4.06 | 7.40 |
| old=true, momentum=full_area | 5.57 | 6.04 |
| old=false, momentum=peak | 5.56 | 5.76 |
| old=false, momentum=directional_area | 5.63 | 5.68 |
| old=false, momentum=full_area | 5.54 | 5.65 |

The failure is concentrated in the dense-center fixture and reaches 2.7x the limit, so it is not measurement noise from the concurrent browser session recorded in the host notes. G9 remains blocked pending a real fix, then a repeat run on the frozen primary device.

## What M3 needs before its exit is honest

1. G6/F12: fixed-clock Legacy forecast, plan, calibration and journal byte equality against a recorded historical reference. `TestChanAdvancedAcceptanceLegacyByteIsolation` now proves the display layer cannot perturb any of those bytes within one run; the recorded-reference and cross-run half of F12 is still open.
2. G3: replay jumps and repeated runs are covered, together with live-store file isolation across cursors and exit. Still open: exercising a live store adapter directly, and the substep/session matrix.
3. G4/F09: full backfill and recovery chain, real historical price revision, and an independently established seal for any non-vendor source.
4. G7: request-count and cancellation-leak instrumentation. `TestChanAdvancedAcceptanceQueueAndFeedLifetime` now bounds queue growth and proves cancellation retires slots and cache; live transport counters and goroutine inspection remain open.
5. G9: fix the seven failing `dense_consolidation` combinations, rerun the formal sampler on the frozen primary device, then compare against Legacy on the same machine.
6. G8: real-device acceptance on macOS arm64 and Windows x64.

M4 does not start, and no release is cut, until G0–G9 all pass. Minimal-intrusion scope is unchanged: this batch touches documentation only. No production code, test code, provider request, subscription, persistence, parameter index or CI workflow change. G9 gap remains the governing blocker.

## G9 remediation slice 1 — reusable fractal prefix index

`work/chanlun/structure.go` now exposes the merge stage (`chanMergeBars`), the pivot stage (`chanFractalsFromMerged`) and an immutable per-analysis prefix index, so `advancedProofContext.snapshot` no longer recomputes `Fractals` over the whole prefix for every probe. `Fractals` keeps its exact public behaviour.

Measured on macOS arm64 / Go 1.27.4, `BenchmarkChanAdvancedProfileDense`, back-to-back A/B, 200 iterations each:

| Version | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| before | 4.62 / 5.07 ms | 7.34 MB | 11 716 |
| after | **3.49 / 3.52 ms** | **5.91 MB** | 11 492 |

Digests are unchanged, which is the guard that the optimisation did not move any identifier: `input=ff0c7436…`, `result=d4b63428…`. `go test ./chanlun` (reference/golden suites) and the full offline suite stay green.

Two further slices were measured, and one was rejected on evidence:

- Pooling the shared hash buffer behind `json.NewEncoder` cut allocations 13% but made every call 15-18% slower, so it was reverted. The digests stayed identical, so the idea is sound but not worth it.
- Preallocating the fractal and pen result slices cuts bytes per op from 5.91 MB to **5.72 MB**, but only if the empty case still returns nil: an empty non-nil slice serializes as `[]` where the reference emits `null`, which broke the M1/M2 Python parity gate until it was restored.

Running total for the dense profile, back-to-back on one machine: 7.34 MB / 4.62-5.07 ms before, **5.67 MB / 3.48 ms** after, digests unchanged (`input=ff0c7436…`, `result=d4b63428…`), 1727 offline tests and the reference suites green.

### G9 campaign status: still failing, parked by decision

Two back-to-back formal runs on the same commit (`a26e051`, 144 sessions each) fail on **the same six combinations**, all `dense_consolidation` with `ZoneMode=normal`, in the 4.96-5.12 ms band against the 5.000 ms limit: run 1 had 14 failing sessions with a 5.104 ms maximum, run 2 had 18 with 5.118 ms. `trend` and `inclusion_alternation` pass 48/48 in both runs. The gap is therefore stable at roughly 2% and is not run-to-run variance.

Three further ideas were measured and rejected rather than assumed: pooling the shared hash buffer behind `json.NewEncoder` (-13% allocations, +15-18% time), pooling the large fingerprint buffer (zero change), and replacing only the fingerprint with a hand-written byte-identical encoder (zero change). The last one shows the JSON cost is spread across every `stableAdvancedHash` call site, so only a whole-chain rewrite could move it, and that touches the identifier path.

Work is parked here by operator decision; the remaining 2% needs either the whole hash-chain rewrite or the frozen primary device. G9 stays FAIL and blocking: M3 exit, M4 and any release remain gated on it.

This does not by itself close G9: the failing sessions were 5.5–13.5 ms P95 and must be re-measured with the formal sampler before the gate verdict changes. G9 remains FAIL until that run passes.
