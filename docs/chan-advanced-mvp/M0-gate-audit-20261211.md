# M0 — frozen package reconciliation and gate evidence (2026-12-11)

**M0 BLOCKED; G0 FAIL (missing required captured reference input, not an observed Legacy algorithm regression). Do not enter M1.** This report supplements M0-preflight.md; it does not alter the design package or mark a stage complete.

## Baseline manifest / M0-01
- Package: openbar-chan-advanced-mvp-v1.0.zip, 14 files, unzip -t successful; SHA256 17861ef1104c6c2bb9441c1d7b9b104580f8f66e6c527e9221502f6ab523b804.
- REFERENCE_CONFIG.json raw file SHA256 4de924bdd0a127821bcbe02951c687c66f6d07a29b7f0fdec2d18838c1cc5513 (not the algorithm canonical config hash).
- OpenBar release/upstream-v017 and annotated tag v0.17.0.202612111114 (tag object 41311204980f21f0f37ee2e32944102317166539) resolve to d88d74942de5704be2d5eee567616aea5dd2547e.
- Pinned chan.py 7d123abd085e00a2949667d5fe6abfe4f6c934d7 and trend-workbench 6c2bcd9d9c6e904dd78e844f3e424880381f78c4 confirmed by GitHub Git commit API.
- Existing feat/chan-advanced-mvp head 38a10ccb40596bcee7b1e3c8551abf66adbaeba5; compare: ahead 1, behind 0, merge base exactly d88d74942de5704be2d5eee567616aea5dd2547e. Prior changes: CI +55/-6, M0-preflight.md +45, default-profile audit tool +62. No production Go changes. Preserve this history.
- Local git 2.47.3, Go 1.23.2, Node 22.16.0, Python 3.13.5. work/go.mod requires Go 1.27.3 and CI Node 24. No local checkout; git -C /mnt/data status --short fails (not a git repository); git ls-remote https://github.com/One-Piecs/OpenBar.git fails exit 128 (Could not resolve host: github.com). Remote refs do not establish a clean user working tree.
- Pinned LICENSE files: OpenBar MIT (2026 margbug01), chan.py MIT (2022 Memos), trend-workbench root Apache-2.0, not MIT. No reference source copied. Preserve relevant licenses; review any future vendoring.
- M0-01 PENDING: local clean checkout and toolchain/dependency provenance not independently verified.

## M0-02: targeted actual source checks (not exhaustive)
- work/indicator.go:179 registers chanIndicator; :336 fix, :350 existing parameter fit/default handling, :427 cloneIndicator; :542 series.update, :562 updateChanStructure.
- Actual registration work/chan_draw.go:9–24: indices 0 pen rule (new default), 1 fractals, 2 pens, 3 segments, 4 pen zones, 5 segment zones, 6 class-three signals, 7 forecast price callouts, 8 momentum/divergence, 9 breakout VWAP. Defaults indices 1–8 on, 9 off; first possible append index 10. work/chan_chart_controls.go:49–51 toggles Params[7]; preserve.
- work/chan_state.go:99–104 sole checked structure update writes s.structure = analyzeChan, s.divergenceSignals = chanlun.DivergenceSignals, s.bias = assessChan. work/chan_runtime.go:271–272 passes those into forecast, :297 syncs forecast snapshot; :52 plan key uses old and VWAP. No Advanced writes permitted.
- work/chan_overlay.go:43/48 reads Legacy structure/divergence; work/chan_detail_view.go:39/51 uses bias/structure. work/chan_history_view.go:70/80/91/107 consumes structure, divergence and bias/CoordinatePlans. work/chan_forecast_snapshot.go:48/409 and work/chan_plan_store.go:189/362 are existing key/path functions.
- work/chan_workspace_view.go:16/21/27 four-page normalization/key/tabs; work/chan_price_panel.go:121 monitor tick; work/market_chan.go:23/34/71 closed input/vendor prefix; work/chan_linked_periods.go:41/65/102/123 cutoff/observations. Keep these boundaries.
- Full repository consumer grep is in CI artifact but binary artifact contents not accessible in this environment. Full call graph, all readers/writers, replay and store key audit remain PENDING; no assertion that the checked paths are exhaustive.

## M0-03: actual CI at 38a10ccb40596bcee7b1e3c8551abf66adbaeba5
Run https://github.com/One-Piecs/OpenBar/actions/runs/48717366229 completed success. Linux job 149755108853, Windows job 149755108467, cross-compile/tools job 149755108778 completed success. Observed successful core, race, Windows full offline unit/UI, market, Wave, vet, cross-build, tool steps. macOS native job not run; previews skipped by design. No full test-count claim from non-verbose logs.

Actual pinned source tools/chan_reference_compare.mjs and work/chanlun/reference_latest_test.go read. Test checks pivots, pens, segments, both zone sets, Factors, BiasLong, structural score and actual HigherDirection. Actual CI log:
```
Generated 20 actual reference prefixes; threshold witnesses: random-800-new=1, random-800-old=1, waves-220-new=-5, waves-220-old=-5
higher-direction rule differences: 0/20 closed-input fixtures
--- PASS: TestChanLatestReferenceParity (0.03s)
PASS
ok  candle/chanlun  0.033s
```
20 baseline passed; extra witness count 0 because positive/negative threshold witnesses already exist in baseline (4 actual cases). Captured count 0: generator's fourth argv (captured input) not passed by CI. Required captured parity not satisfied. Baseline is not captured; no fabricated fixture. Current conversation mount, baseline recursive tree (not truncated) and available project/Library search yielded no verified captured OHLCV fixture. G0 FAIL per AGENTS/ACCEPTANCE missing-reference rule.

Reproduce from the pinned checkout (existing CI actually ran without captured argument):
```sh
node --experimental-strip-types tools/chan_reference_compare.mjs .chan-reference /tmp/chan-reference.json
(cd work && CHAN_REFERENCE_FIXTURE=/tmp/chan-reference.json go test -v -count=1 -run '^TestChanLatestReferenceParity$' ./chanlun)
(cd work && go test -count=1 ./analysis ./chanlun ./confluence ./wave ./pine ./lang ./market ./signalbot ./cmd/pinecheck)
(cd work && go test -race -count=1 ./analysis ./chanlun ./confluence ./wave ./pine ./lang ./market ./signalbot ./cmd/pinecheck)
```
CI artifact https://github.com/One-Piecs/OpenBar/actions/runs/48717366229/artifacts/16487509465 (508314 bytes, GitHub metadata digest sha256:bdf615c47fa1917a599719c0db7705afc3b3a2846cede9f71f8fb363e1bec56c). Archive not downloaded/rehashed; fixture and snapshot internal hashes not independently read. First log fetch 404 BlobNotFound while running, retry after completion succeeded.

## M0-04: actual source review, frozen effective profile not yet executed
Read pinned ChanConfig.py, Bi/BiConfig.py, Seg/SegConfig.py, ZS/ZSConfig.py, BuySellPoint/BSPointConfig.py. Frozen JSON has 45 explicit keys; static review finds direct conf.get keys and BSP para_dict plus explicit -seg overrides. CChanConfig mutates its input dict, so future generator must deep-copy before construction. Static mapping: bi_strict -> is_strict; bi_fx_check -> STRICT; left_seg_method -> left_method PEAK; zs_combine -> need_combine false; macd_algo -> FULL_AREA on buy/sell; segment override SLOPE, bsp1_only_multibi_zs false; bs_type parsed to target_types. The upstream default audit ran successfully in CI, but its code explicitly calls CChanConfig() without frozen parameters. It does NOT verify frozen effective values or single-level raw mapping. No Python smoke/oracle/manifest generated yet. PENDING, not PASS. Do not silently accept unknown override keys; verify both buy/sell and segment configurations.

## M0-05, M0-06, M0-07
- M0-05/M0-06 NOT RUN: no contract/model/config additions, no settings changes; prerequisites not met. Preserve Legacy defaults.
- M0-07 PENDING: existing commit enables push branch and Linux+Windows matrix, reference checkout, Node, parity/benchmark, evidence upload. Existing reference conditions use github.ref_name only, so PR head_ref gating for this branch remains to be corrected before completion. Current push no release/preview; no workflow changes in this reconciliation report. Full branch conditions, preview safety and no-skip review remain required.
- BENCHMARK M0 baseline: existing calibration/market benchmark steps are not the three 2400-bar dataset x old-mode baseline matrix. No raw protocol samples or performance pass claimed.

## Gates and next permitted steps
G0 FAIL (missing captured); G1/G2/G3/G4/G5/G6/G7/G8/G9 NOT RUN for Advanced (existing Legacy CI is supporting evidence only). M0-01/02/04/07 PENDING, M0-03 partial / blocked, M0-05/06 NOT RUN. M1–M4 not started. No candidate, signed build, tag, version bump, release, merge or force push.

Provide verified closed, same-source captured OHLCV with provenance and exact time/interval/session/adjustment, and user local git status if local work is relevant. Existing generator expects 1..20 entries with name, old (bool), bars (35..5000), fields T (integer ms, strictly increasing, divisible by 1000), O/H/L/C/V (finite, valid OHLCV). Do not reconstruct closed bars from tick/quote captures without evidence. Keep sensitive data out of git. Run generator with captured JSON as final argument, verify all cases and hashes, then execute frozen CChanConfig profile/smoke and complete full consumer/compatibility/CI audit before M0 exit. Do not enter M1 until all required M0 evidence is real and passing.
