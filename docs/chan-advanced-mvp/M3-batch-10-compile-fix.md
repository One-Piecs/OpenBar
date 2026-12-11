# M3 batch 10 compile fix — workspace tester dimensions must match the pinned MyGo API

Baseline e4cad20d994078ac96a1aaba255e00d602933073. CI 48792946785 reports Cross-compile & Tools success and Test (windows-latest) failure; the failure is a build error, not a test assertion: `work/chan_advanced_workspace_test.go:57` passes `width`/`height` into `ui.NewTester`, whose pinned signature in github.com/egoist/mygo v0.11.1 (`ui/api_gen.go:1911`) is `func NewTester(view func(c *Context), width int, height int) *Tester`. The helper was declared `func advancedWorkspaceTester(..., width, height float32)`, so the whole `candle` test binary failed to compile and carried `go vet ./...`, `go test ./...` and both platform test jobs with it. Root cause is the one-line type mismatch plus a process gap: the candidate was pushed after source review only, without compiling the test files.

Fix scope is that single signature, changed to `int`. All three call sites already pass untyped integer constants (320/1400, 280/2100, 280/1600). `tt.SetScale(1.5)` is a real pinned API (`ui/bench_test.go` uses `SetScale(2)`), so the 1.5x DPI coverage is retained unchanged, as are every assertion and every production file. A planning session proposed the identical one-line patch but could not compile it (container Go 1.23.2, no module access); the change was therefore applied and verified in the repository owner's local toolchain under this batch's pre-push gate, and the revision record is this file.

Pre-push gate, now mandatory before any further batch push — both commands must pass from `work/`:

```sh
go vet ./... && go test -run '^$' ./...
```

The second command compiles every test file without running cases, which is the check that would have caught this error. Local results on macOS arm64 with pinned go1.27.4 (go.mod 1.27.3): gate passes, `go test -count=1 ./...` reports 1722 passed in 16 packages (db2569b baseline 1718, +4 workspace cases), `go test -race -count=1 -run '^TestChanAdvanced' .` reports 63 passed, and the targeted workspace/English run reports 5 passed. Batch 10 remains unaccepted until the new CI run for this commit is green; M3-06 does not start before that. Frozen ZIP SHA256 17861ef1104c6c2bb9441c1d7b9b104580f8f66e6c527e9221502f6ab523b804 unchanged, minimal-intrusion scope unchanged, M2 core frozen, G9 strict P95 <5ms gate unchanged.

Still open: M3-02 source-seal limits (nonvendor, daily, crypto) and any real macOS/Windows visual acceptance of the new workspace cards. No production code, no provider request, no subscription, no persistence change in this fix.
