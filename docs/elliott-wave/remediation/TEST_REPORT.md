# Test Report

## Environment

- Go: `go1.27.4 darwin/arm64`
- Worktree: `/Volumes/workspace/playground/stock/OpenBar-wave-remediation`
- Baseline/remote target: `1fee4deef222d8611d9debb2f4e64343b1ceb9c2`

## Results so far

- P0 R01 targeted tests: PASS for `./wave` and `./pine`; prefix, future mutation, historical AsOf, threshold crossing, forming-bar isolation, transition immutability, fixed-mode invalid-bar isolation, and Pine Auto lookahead.
- P0 R02 targeted tests: PASS for latest-wins, pending retention, stale success/error, config/bar/replay/symbol switches, fetch retry, snapshot gate, and visible status.
- R03 targeted tests: PASS for daily/hourly/history revision, same tail close, source/adjustment/calendar/replay identity, refresh without chart change, and invalidation during a blocked fetch.
- `go test -count=1 ./...`: PASS, 757 tests across 9 packages.
- `go vet ./...`: PASS.
- `go test -race -count=1 -run '^TestWave' .`: PASS, 41 tests.
- `go test -race -count=1 ./wave ./pine ./market ./lang`: PASS, 239 tests.
- Latest focused rerun: PASS, 3 root tests and 123 tests across `wave`, `pine`, and `lang`.

The final full-suite, vet, and race matrix must be rerun after all remaining changes. One prior parallel run had a timing-sensitive `TestEastmoneyGap` failure at 69.8ms against an 80ms minimum; its subsequent isolated package matrix passed. That first result remains recorded rather than reclassified.
