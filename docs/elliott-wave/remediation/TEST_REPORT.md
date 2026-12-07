# Full Verification & Test Report (`TEST_REPORT.md`)

**Branch**: `fix/wave-engine-correctness` · **Baseline**: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2` · **Host**: `Apple M5` (`darwin/arm64`), `go1.27.4`

All results below were observed directly from clean post-edit executions in `/Volumes/workspace/playground/stock/OpenBar-wave-remediation/work` (unless noted as skipped opt-in or remote-only):

## 1. Full Verification Matrix (Observed Outputs)

| Check / Command | Scope | Observed Result | Status |
| :--- | :--- | :--- | :--- |
| `go run tools/wave_golden_manifest.go -verify` | SHA-256 & byte-size check across all 8 `golden_*.json` + metadata | `ok: verified 8 golden fixtures in work/wave/testdata/MANIFEST.json` | **PASS** |
| `go build -o /dev/null tools/wave_golden_manifest.go` | Standalone CLI compilation | Exit `0` (0 warnings) | **PASS** |
| `cd work && go vet ./...` | All Go packages (`darwin/arm64`) | Exit `0` (0 warnings) | **PASS** |
| `cd work && GOOS=windows GOARCH=amd64 go vet ./...` | Cross-platform static vet (`windows/amd64`) | Exit `0` (0 warnings) | **PASS** |
| `cd work && go test -count=1 ./...` | Full 9-package offline deterministic repository suite | **`878 passed in 9 packages`** (0 failed; opt-in `CANDLE_SHOTS` / `CANDLE_LIVE` tests skip cleanly when env vars unset) | **PASS** |
| `cd work && go test -race -count=1 ./wave` | `./wave` (unit, causality, 8 deep `1e-6` golden parity, manifest, 15 regimes, 8 seeded properties, full-series parity, calendars) | **`119 passed in 1 packages`** (0 data races) | **PASS** |
| `cd work && go test -race -count=1 ./wave ./pine ./lang ./market ./signalbot` | 5 core pure-Go packages under Race Detector | **`317 passed in 5 packages`** (0 data races) | **PASS** |
| `cd work && go test -race -count=1 -run '^TestWave\|TestEnglishShowsNoChinese\|TestLicensesHaveEveryModule' .` | Root Wave async, cache, R01–R11 UI tests, i18n check, license completeness under Race Detector | **`94 passed in 1 packages`** (0 data races) | **PASS** |
| `cd work && for f in ../docs/elliott-wave/examples/*.pine; do go run ./cmd/pinecheck "$f"; done` | All 5 shipped Wave Pine v6 scripts | **`5 / 5 OK`** (`221µs–413µs` compile, `410µs–557µs` run) | **PASS** |
| `ruby -ryaml -e '...'` (`ci.yml`, `release.yml`) | GitHub Actions YAML structural validation + local CI gate run | `YAML OK: ci.yml` & `release.yml`; local CI gate `19 ./wave` + `7 ./pine` pass | **PASS** (remote CI runners pending push) |
| `cd work && go build -o /tmp/openbar-wave-darwin .` | macOS `darwin/arm64` full desktop binary | Compiled **`33.4M`** cleanly (removed after test) | **PASS** |
| `cd work && GOOS=windows GOARCH=amd64 go build -o /tmp/openbar-wave-windows.exe .` | Windows `windows/amd64` PE cross-build on macOS | Compiled **`36.6M`** cleanly (removed after test) | **PASS** (cross-compiled; Windows runtime not executed locally) |

## 2. Suite Highlights

- **Deep Golden Parity (`work/wave/parity_test.go`)**: All 8 WaveDesk linear fixtures pass field-by-field comparison at `1e-6` float tolerance (`Pivots`, `ConfirmedPath`, `PendingPath`, `WaveMarks`, `Active`, `Parent`, `Constraints`, `Breach`, `Fibonacci` + `Position.Lower`/`Upper`, `Scenarios`, `Segments`, `SubWaves`, `ParentSkeleton`, `Coverage`, `HourlyCoverage`, `Factors`).
- **15 Market Regimes (`work/wave/regimes_test.go`)**: Covers bull/bear 5-wave trends, wide & low-ATR chop, ±20% gaps & limit bars, V-reversals, false-breakout invalidation, SOXL-style ETF overlap, 20x hyper-growth `ScaleAuto -> ScaleLog`, `1e-4` vs `1e5` split/reverse-split invariance, `<20` bar listing, NaN/duplicate/out-of-order dirty feed & historical revision, forming bar exclusion, Thanksgiving + Black Friday `13:00 ET` early close, and invalidated-parent child blocking.
- **8 Seeded Property Tests (`work/wave/property_test.go`)**: PCG-seeded tests covering Prefix Invariance (`Linear`/`Log`/`Auto`), Future Mutation Invariance (replay & live), `0.125x/8x/1024x` Scale Invariance, Pivot/Time Geometry, No NaN/Inf, Positive Log Prices, Deterministic JSON Output, and `NormalizeBars` Permutation Invariance + Replay Equivalence.
- **Zero-Network / Honest Skips**: `rg -n 't\.Skip'` across `work/` confirms every skipped test is guarded solely by opt-in environment variables (`CANDLE_SHOTS`, `CANDLE_README`, `CANDLE_LIVE`, local hub daemon). No regression or failing assertion is masked.
