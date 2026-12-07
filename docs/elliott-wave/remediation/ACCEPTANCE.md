# V1.1 Remediation Final Acceptance & Quality Gates (`ACCEPTANCE.md`)

**Branch**: `fix/wave-engine-correctness` · **Baseline**: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2` · **WaveDesk Ref**: `824e95695460d845076d3a03347478ac62a3ce8e`

## 1. Q0 – Q8 Quality Gate Matrix (Honest Final Verdict)

| Gate | Assessment Area | Status | Evidence & Honest Caveats |
| :--- | :--- | :--- | :--- |
| **Q0** | Branch isolation, baseline SHA, untouched main checkout, MIT license compliance | **PASS** | Isolated worktree `fix/wave-engine-correctness`; main repo untouched; `TestLicensesHaveEveryModule` & `licenses/WaveDesk/LICENSE` pass. |
| **Q1** | WaveDesk linear golden parity, deep struct checks, regime & property tests | **PASS** | `TestGoldenParity` passes all 8 fixtures field-by-field (`1e-6` float tol); `TestGoldenManifestIntegrity` + `tools/wave_golden_manifest.go -verify` pass; 15 regimes + 8 seeded properties pass under `-race`. Unsupported diagonals/triangles/complex combos excluded & documented. |
| **Q2** | Linear / Log / Auto causality & zero lookahead | **PASS** | Prefix invariance, post-`AsOf` future mutation invariance (replay + live), forming-bar exclusion, and scale transition immutability verified across `Analyze`, `EvaluateSeries`, `EvaluateFullSeries`, and Pine `wave.*`. |
| **Q3** | Authoritative calendars, ETH/overnight, `AsOf` / `ObservedAt` time semantics, MTF revision | **PASS** | `openbar-calendar-v4-authoritative` (`XNYS` 1998–2027, `XSHG`/`XSHE`/`XHKG` 2020–2026); unknown markets & out-of-coverage fail closed; full `ComputeDataRevisionAll` + `DataSource`/`Adjustment` cache keys pass. Production years beyond 2026/2027 require table updates. |
| **Q4** | Native UI, 4-layer config precedence, case-sensitive degrees, Confluence & bilingual UI | **PASS** | `TestEnglishShowsNoChinese`, `TestWaveConfigPrecedence*`, `TestWaveR11*` pass under `-race`. Legacy v1 saved `Params` array ambiguity cleanly scoped in `MIGRATION.md`/`KNOWN_LIMITATIONS.md`. |
| **Q5** | Historical replay, frozen snapshots, same-bar ambiguity & invalidation lifecycle | **PASS** | Confirmed `"active"` setups only; `Ambiguous = true` on same-bar breach+target; `res.AsOfMs` timestamps; seq-guarded non-blocking `snapshotWriteCoord` + `close()` barrier; strict replay isolation. |
| **Q6** | Unified Native / Pine Full kernel, fail-closed Full context & sticky Local invalidation | **PASS** | `EvaluateFullSeries` shares `analyzeFromMarketBarsWithCounts` with `Analyze`; `attachWaveFullEnv` & `attachWaveAlertFullEnv` inject aligned states; missing/stale MTF context fails closed (`"unavailable"`); 5/5 `examples/*.pine` pass `pinecheck`. |
| **Q7** | Byte-weighted LRU, singleflight waiter refcounting, Race Detector & 10-scenario benchmarks | **PASS** | `317` core + `94` root `-race` tests pass (`0` races); `TestWavePerfMetricsReport` (`p50=2.23ms`, `HeapInuse=4.11 MiB` under 10k LRU); same-machine baseline vs HEAD benchmarks recorded honestly in `BENCHMARK.md`. |
| **Q8** | Full offline regression, static vet, builds, CI workflows & complete deliverables | **PARTIAL** | Local `go test -count=1 ./...` (**878 passed**), `go vet` (`darwin/arm64` & `windows/amd64`), darwin (`33.4M`) & windows PE (`36.6M`) builds, Ruby YAML check, and all 25 deliverables **PASS**; marked **PARTIAL** honestly because remote GitHub Actions runners (`ubuntu-latest`/`windows-latest`/`macos-15`) & live Windows GUI execution have not run on remote until push, and `CANDLE_LIVE` / `CANDLE_SHOTS` opt-in suites are skipped offline. |

## 2. Mandatory Blocking Criteria Verification (Section 15)

| Blocking Criterion | Result |
| :--- | :--- |
| 1. Future data leakage (`ScaleAuto`, forming bar, post-`AsOf`) | **CLEARED** — 0 leakage (`property_test.go`, `causality_test.go`) |
| 2. Historical signals mutating on future bars | **CLEARED** — Prefix & future-mutation invariance pass (`Linear`/`Log`/`Auto`) |
| 3. Stale async tasks overwriting newer state / cache / snapshots | **CLEARED** — `requestSeq` + `acceptWaveAnalysisResult` + `epoch` gate (`0` races) |
| 4. Historical revisions failing to invalidate cache / snapshots | **CLEARED** — `ComputeDataRevisionAll`, `chartRev`, snapshot `"history-changed"` |
| 5. Pine Full mode diverging from Native engine | **CLEARED** — Shared `analyzeFromMarketBarsWithCounts` via `EvaluateFullSeries` + fail-closed `"unavailable"` |
| 6. Replay reading future full higher-timeframe data | **CLEARED** — Pre-`NormalizeBars` `AsOf` cutoff + incomplete higher-bucket truncation |
| 7. Data races detected by Race Detector | **CLEARED** — `0` data races across `411` `-race` test executions |
| 8. Regression in Chan Theory, Market feeds, or generic Pine | **CLEARED** — Full 9-package `go test -count=1 ./...` passed (`878 passed, 0 failed`) |

## 3. Quant Workbench Readiness & Merge / Release Recommendation

1. **Quant Workbench Integration**: **Approved (within documented scope)**. `candle/wave` (`Analyze`, `EvaluateFullSeries`, `ProjectBarWaveState`, `ResolveBarCloseTimeForSession`, `ComputeDataRevisionAll`) is pure Go, deterministic, zero-lookahead, `AlgorithmVersion`-stamped (`wave-v5-unified-causal`), and fail-closed on unsupported calendars or out-of-coverage dates (`2020–2026` CN/HK, `1998–2027` US). Consumers must treat S1/S2/S3 scenarios & confluence scores as geometric signals (never probabilities) and remain within supported Impulse/ABC patterns.
2. **Merge & Release Readiness**: **Ready for Push & PR Verification**. Code, Race Detector, full offline tests, cross-compilation, CI/release gates, and documentation are complete cleanly on `fix/wave-engine-correctness`. Push branch / open PR to trigger remote `ubuntu-latest`, `macos-15`, and `windows-latest` CI confirmation before merging or tagging a release.
