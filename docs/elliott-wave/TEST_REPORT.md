# Test Verification Report (`TEST_REPORT.md`)

**Branch**: `feat/elliott-wave-engine`
**Base (`origin/feat/chan-chart-overlay`)**: `ee9d9ae7f12d71d3d5cec50d2a0afc0917d50c94`
**WaveDesk Reference**: `824e95695460d845076d3a03347478ac62a3ce8e`
**Test Host**: `Apple M5` (10 cores), `32 GiB` RAM, macOS (`darwin/arm64`), `go1.27.4`

## 1. Final Post-Edit Suite Results

All tests below were executed offline after all P0–P11 code, visual drawing fixes, and license synchronization edits completed:

| Check Command | Scope | Result | Notes |
| :--- | :--- | :--- | :--- |
| `cd work && go test -count=1 ./...` | Full Go repository suite (9 packages) | **691 passed, 0 failed, 0 skipped** | Deterministic offline suite (`testApp()` stubs all network feeds & icons) |
| `cd work && go vet ./...` | macOS (`darwin/arm64`) static analysis | **Clean (0 warnings)** | — |
| `cd work && GOOS=windows GOARCH=amd64 go vet ./...` | Windows (`windows/amd64`) cross-vet | **Clean (0 warnings)** | — |
| `cd work && go test -race -count=1 ./wave ./pine ./market ./lang` | Data race detector across core, Pine, market & i18n | **208 passed, 0 failed** | `0` data races |
| `cd work && go test -race -count=1 -run "TestWaveDataManager\|TestWavePerf" .` | Multi-chart MTF fetch dedupe, cancel, revision invalidation, bounded LRU | **7 passed, 0 failed** | `0` data races |
| `cd work && go test -count=1 ./lang` | String table completeness (`TestEnglishForEveryText`) | **2 passed** | Verified every `lang.T`/`lang.F` key has an English mapping |
| `cd work && go test -count=1 -run "TestEnglishShowsNoChinese\|TestLicensesHaveEveryModule" .` | English UI leak check + license bundle completeness | **2 passed** | Covers dark/light/dialog/detail panel + WaveDesk MIT entry |
| `cd work && go test -v -run TestGoldenParity ./wave` | Python WaveDesk vs Go engine offline parity | **9 passed (8 fixtures + parent)** | Exact match across regular 6TF, extended ETF, 1M/1W/1D degradation, 10d insufficient, `2026-11-27` Black Friday historical `AsOf` early close, DST, Fine preset |
| `cd work && for f in ../docs/elliott-wave/examples/*.pine; do go run ./cmd/pinecheck "$f"; done` | Pine Script v5/v6 CLI compile + 600-bar synthetic run | **5 / 5 OK** | Compile `184µs–1.12ms`, run `318µs–472µs`, 0 warnings |
| `cd work && go build -o /tmp/openbar-wave-darwin .` | macOS native desktop binary | **Compiled (`32.9 MB`)** | Binary deleted after verification |
| `cd work && GOOS=windows GOARCH=amd64 go build -o /tmp/openbar-wave-win.exe .` | Windows `windows/amd64` native cross-build | **Compiled (`36.0 MB` PE)** | Binary deleted after verification |

## 2. Upstream Reference Baseline (`/tmp/WaveDesk`)

| Command | Result |
| :--- | :--- |
| `uv run --python 3.12 --with-requirements requirements.txt --with pytest python -m pytest tests/test_engine.py tests/test_scenarios.py -q` | **32 passed in 6.22s** |

## 3. Offscreen UI Screenshot Audit (`CANDLE_SHOTS`)

5 screenshots (`1440x900`) generated offline by `TestWaveCaptureScreenshots` (`work/wave_ui_test.go`) were audited by an independent visual inspector subagent:
- `wave_dark_overlay.png`: Dark theme `EW` + `AutoFib` + right-side Wave panel (`1`, `S1 81826.44`, `S2 80496.24`, `S3 75737.04`, golden zone).
- `wave_light_overlay.png`: Light theme contrast & layout verification.
- `wave_chan_coexist.png`: Dual `Chan` (blue `#2962ff`) + `EW` (teal `#14b8a6`) coexistence, staggered AutoFib labels avoiding Chan trade plan cards, plus visible `缠波结构共振` Confluence card & `波浪分析快照`.
- `wave_english_ui.png`: English locale (`en`) with 0 stray Chinese characters in UI/panels.
- `wave_replay_snapshot.png`: Bar Replay (`423/600`) with isolated `WaveSnapshot` and synchronous canvas recalculation.
