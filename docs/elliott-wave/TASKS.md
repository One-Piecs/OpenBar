# OpenBar Elliott Wave Engine — Execution Tasks (`TASKS.md`)

- **Branch**: `feat/elliott-wave-engine`
- **Base (`origin/feat/chan-chart-overlay`)**: `ee9d9ae7f12d71d3d5cec50d2a0afc0917d50c94`
- **WaveDesk Reference**: `824e95695460d845076d3a03347478ac62a3ce8e`
- **Q0 Baseline Run**: `Go test: 627 passed in 8 packages` (15s, 2026-12-06)

## Phase Checklist

- [x] **P0**: Setup isolated worktree, record SHAs & baseline (`627 passed in 8 packages`), add WaveDesk MIT notice, create `DESIGN.md`, `PARITY_MATRIX.md`, `TASKS.md`
- [x] **P1**: Implement `work/wave/` core (`types.go`, `config.go`, `atr.go`, `pivots.go`, `rules.go`, `validation.go`) + `engine_test.go` (`9 passed` with `-race`)
- [x] **P2**: Implement `calendar.go`, `subdivision.go`, `multitimeframe.go`, `work/wave_data.go` + `calendar_test.go`, `wave_data_test.go` (`14 ./wave + 2 wave_data` passed with `-race`)
- [x] **P3**: Implement `fibonacci.go`, `scenarios.go`, `engine.go` + `scenarios_test.go`, `causality_test.go` (`23 passed` in `./wave` with `-race`)
- [x] **P4**: Integrate native `wave` & `autofib` overlays (`wave_indicator.go`, `wave_draw.go`, `indicator.go`, `pane.go`, `draw.go`, `settings.go`) + offscreen `ui.Tester` tests (`44 Wave/Chan/English tests + 25 wave/lang tests passed`)
- [x] **P5**: Implement parameter management, settings/workspace persistence (`settings.go`, `bundle.go`, `workspace.go`), right-side `wave_detail_view.go`, and `lang/en.go` bilingual support (`46 Wave/Chan/English + 25 wave/lang passed`)
- [x] **P6**: Implement causal replay isolation (`wave_replay.go`) and frozen snapshots (`wave_snapshot.go`) + `wave_causality_test.go` (`23 ./wave + 15 Wave/English + 2 lang passed` with `-race`)
- [x] **P7**: Implement Pine Script private `wave.*` extensions (`work/pine/wave.go`, `scripts.go`) + 5 example `.pine` files + `cmd/pinecheck` & `wave_test.go` (`60 ./pine` w/ `-race`, `5 cmd/pinecheck`, `18 root Wave/English/Script` passed)
- [x] **P8**: Implement independent Chan + Wave confluence (`wave_confluence.go`) + `wave_confluence_test.go` (`65 Confluence/Chan/Wave/English + 62 lang/pine` passed)
- [x] **P9**: Performance benchmarks (`bench_test.go`, `wave_perf_test.go`), targeted optimization (`PriceSlice` binary search + `O(N)` `EvaluateSeries`), and `BENCHMARK.md` (`197 ./wave/pine/market + 7 TestWaveDataManager/Perf` w/ `-race`)
- [x] **P10**: Python/Go Golden Fixture parity suite (`parity_test.go` + `testdata/golden_*.json`: 8/8 fixtures & 32 `-race` `./wave` tests passed)
- [x] **P11**: License sync (`tools/licenses.go`), real UI screenshots, complete Q0–Q8 gates, full docs (`API.md`, `DATA_SEMANTICS.md`, `PINE_EXTENSIONS.md`, `TEST_REPORT.md`, `ACCEPTANCE.md`, `KNOWN_LIMITATIONS.md`, `USER_GUIDE.md`, `REPORT.html`), root doc updates, `/deslop` & final commit

## Quality Gates (Q0–Q8)

- [x] **Q0**: Baseline checks (branch created, base untouched, 627 baseline tests recorded, MIT notice added)
- [x] **Q1**: Algorithm correctness (unit + golden parity: 8/8 Python WaveDesk fixtures bit-for-bit match)
- [x] **Q2**: Causality & zero-lookahead (prefix invariance, replay equivalence, unclosed bar invariance)
- [x] **Q3**: Market data & multi-timeframe (early close, DST, overnight, degradation, revision invalidation)
- [x] **Q4**: Native UI (rendering, Chan+Wave coexistence, themes, bilingual en/zh-CN, offscreen `ui.Tester` + 5 audited PNGs)
- [x] **Q5**: Replay & snapshot (isolation, state transitions, target/invalidation tracking, persistence)
- [x] **Q6**: Pine Script (`wave.*` functions, history indexing, zero lookahead, `cmd/pinecheck`, regressions)
- [x] **Q7**: Performance & concurrency (1k–100k benchmarks, race detector, bounded caches, cancellation)
- [x] **Q8**: Build & release compatibility (`go test`, `go vet`, `-race`, `darwin/arm64`, `windows/amd64`, `./lang`, licenses)
