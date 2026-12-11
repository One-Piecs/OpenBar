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
| G2 causal correctness | core prefix proof, six BSP kinds, candidate isolation, trusted selector (`chanlun/bsp_causal_test.go`, `chan_advanced_draw_test.go`) | one end-to-end record of all six BSP kinds produced by the real core and reaching the trusted application display | PENDING |
| G3 Replay | forward/backward/exit, substep sealing, historical cache (`TestChanAdvancedReplayRawRepairAndCursor`, `TestChanAdvancedReplaySubstepExactClose`, `TestChanAdvancedLinkedRuntimeReplayCutoffCache`) | arbitrary-jump replay, repeated replay runs, isolation of writes into the old live store | PENDING |
| G4 data reliability | exact row seal, gap, revision, epoch, trading calendar (`TestChanAdvancedVerifiedSuffixAdmission`, `TestChanAdvancedSuffixRepairAndCalendarBoundaries`) | full backfill, window shrink, historical price revision under a real provider, background recovery, non-vendor source seals | PENDING |
| G5 multi-period | independent peer cache, crosshair cutoff, LoadedAt clipping, template switching (`TestChanAdvancedLinkedRuntime*`, `TestChanAdvancedPeerSnapshotClippingAndBound`) | full 1h/1d templates, overnight session permission, real adjustment and source switching | PENDING |
| G6 Legacy compatibility | parameter migration, structure equivalence, original cache isolation, save/restart (`TestChanDivergenceLabelsAndLegacyParams`, `TestChanUpgradeFromV017Settings`, `TestChanAdvancedTailDoesNotInvalidateLegacy`) | fixed-clock byte equality for Legacy forecast, plan, calibration and journal output (F12) | PENDING |
| G7 load and async | job merging, cancellation, lifetime, 63 race cases | WS/subscription/history request counts and post-cancel resource leak checks | PENDING |
| G8 UI and coexistence | four pages, bilingual, offscreen HiDPI, Renko, VPVR, dock (`TestChanAdvancedWorkspace*`, `TestChanAdvancedDisplayOverlayOffscreen`, `TestEnglishShowsNoChinese`, `TestChanWorkspaceMonitorAcrossTabs`) | real macOS arm64 and Windows x64 build acceptance | PENDING |
| G9 performance and device | preliminary 960-sample sampler from the f220221 Ubuntu CI log: P95 min 1.839 ms, max 11.071 ms, 34/48 configurations strictly below 5 ms; `BenchmarkChanAdvancedProfileDense` 7.201 ms mean and `BenchmarkChanAdvancedProfileTrend` 2.049 ms mean on a shared runner | the formal dedicated run: 48 configurations x 3 independent sessions = 144 sessions, 14 400 warmups, 144 000 timed samples, every session P95 strictly below 5 ms, with host notes and a clean checkout | PENDING |

G9 stays a blocking gate. `advancedP95Pass` rejects exactly 5 ms and accepts only strictly smaller values; `TestChanAdvancedP95` skips unless `CHAN_ADVANCED_P95_REPORT` and `CHAN_ADVANCED_P95_HOST_NOTES` are supplied, so the passing `TestChanAdvancedP95Harness` in CI is statistics-fixture evidence, not performance acceptance. Mean benchmark times on a shared runner must not be reported as a speedup or as a gate result.

## What M3 needs before its exit is honest

1. G6/F12: fixed-clock Legacy forecast, plan, calibration and journal byte equality against a recorded reference.
2. G3: arbitrary-jump and repeated replay, plus isolation of writes into the superseded live store.
3. G4/F09: full backfill and recovery chain, real historical price revision, and an independently established seal for any non-vendor source.
4. G7: request-count and cancellation-leak instrumentation.
5. G9: the formal dedicated sampler run above, then same-machine Legacy comparison.
6. G8: real-device acceptance on macOS arm64 and Windows x64.

M4 does not start, and no release is cut, until G0–G9 all pass. Minimal-intrusion scope is unchanged: this batch touches documentation only. No production code, test code, provider request, subscription, persistence, parameter index or CI workflow change. G9 gap remains the governing blocker.
