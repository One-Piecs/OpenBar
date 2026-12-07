# Acceptance Gate Report (`ACCEPTANCE.md`)

**Active Remediation Branch**: `fix/wave-engine-correctness` (from baseline `1fee4deef222d8611d9debb2f4e64343b1ceb9c2`; see [remediation/ACCEPTANCE.md](./remediation/ACCEPTANCE.md) & [remediation/REPORT.html](./remediation/REPORT.html) for complete V1.1 audit)
**Reference (`WaveDesk`)**: `824e95695460d845076d3a03347478ac62a3ce8e`

## Q0 – Q8 Quality Gate Verification Matrix

| Gate | Requirement | Verification Evidence | Status |
| :--- | :--- | :--- | :--- |
| **Q0** | Isolated worktree branch; baseline commit & SHA recorded; base & `main` untouched; WaveDesk MIT license preserved | Worktree on `fix/wave-engine-correctness`; main checkout untouched; `TestLicensesHaveEveryModule` & `licenses/WaveDesk/LICENSE` pass | **PASS** |
| **Q1** | Algorithm parity, deep field golden checks, 15 regimes & 8 seeded properties | `TestGoldenParity` (**8/8 exact `1e-6` field parity**), `TestGoldenManifestIntegrity`, `regimes_test.go`, `property_test.go` (`119 passed` in `./wave -race`) | **PASS** |
| **Q2** | Zero lookahead & prefix causality across Linear / Log / Auto | Prefix & future-mutation invariance (`causality_test.go`, `property_test.go`), forming-bar isolation, Pine Auto lookahead tests | **PASS** |
| **Q3** | Authoritative calendars, ETH/overnight, `AsOf` / `ObservedAt` semantics & MTF revisions | `openbar-calendar-v4-authoritative` (`XNYS` 1998–2027, `XSHG`/`XSHE`/`XHKG` 2020–2026), fail-closed unknown/out-of-coverage, full `ComputeDataRevisionAll` | **PASS** |
| **Q4** | Native MyGo UI, 4-layer config precedence, case-sensitive degrees & bilingual UI | `TestEnglishShowsNoChinese`, `TestWaveConfigPrecedence*`, `TestWaveR11*` pass under `-race` (`SchemaVersion=2` + Reset to Preset) | **PASS** |
| **Q5** | Replay isolation, confirmed-only snapshots, same-bar ambiguity & invalidation propagation | `newWaveSnapshot` (`active` only), `Ambiguous=true`, `res.AsOfMs`, seq-guarded async persistence + `close()` barrier, parent invalidation blocks children | **PASS** |
| **Q6** | Unified Native / Pine Full kernel (`EvaluateFullSeries`) & fail-closed context | `EvaluateFullSeries` shares `analyzeFromMarketBarsWithCounts`, `wave.mode()` (`full`/`local`/`unavailable`), 5/5 `examples/*.pine` `pinecheck` OK | **PASS** |
| **Q7** | Performance, byte-weighted LRU, singleflight waiter refcounting & Race Detector | `317` core + `94` root `-race` tests (0 races); same-machine `1fee4de` vs HEAD benchmarks (`remediation/BENCHMARK.md`, `EvaluateFullSeries500`: `31.28 ms/op`, `p50=2.23 ms`) | **PASS** |
| **Q8** | Full regression, vet, dual builds, CI workflows & deliverables | Local `go test -count=1 ./...` (**878 passed**), `go vet` (`darwin` + `windows`), `darwin` (`33.4M`) & `windows` PE (`36.6M`) builds pass; marked **PARTIAL** strictly because remote CI runners & Windows runtime execution await push | **PARTIAL** |

## Deliverables Checklist (`docs/elliott-wave/`)

1. `DESIGN.md` — Port architecture & non-goals
2. `PARITY_MATRIX.md` — Line-by-line WaveDesk -> OpenBar mapping & intentional deltas
3. `TASKS.md` — Phase & Q0–Q8 checklist
4. `API.md` — Public Go `candle/wave` contract for UI & Quant Workbench
5. `DATA_SEMANTICS.md` — Calendars, DST, early close, RTH/ETH, causality & replay semantics
6. `BENCHMARK.md` — Hardware specs, Before/After optimization metrics, 1k–100k scaling & race stress
7. `PINE_EXTENSIONS.md` + `examples/*.pine` (5 scripts) — `wave.*` docs & verified Pine examples
8. `USER_GUIDE.md` — Bilingual usage & configuration guide
9. `KNOWN_LIMITATIONS.md` — Explicit structural & scope boundaries
10. `TEST_REPORT.md` — Exact post-edit test/vet/race/build results
11. `ACCEPTANCE.md` — Q0–Q8 gate verification matrix
12. `REPORT.html` + `screenshots/*.png` (5 PNGs) — Self-contained Chinese HTML report with inline SVGs & embedded PNGs
