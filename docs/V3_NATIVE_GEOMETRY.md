# Explicit V3 native geometry controller (experimental)

The private main-package controller owns a v3feed Store and Client. Each
explicit refresh consumes one HTTP Step or bounded WS batch, selects an
independently pinned factor record, converts a whole forward projection to
native market.Bar, executes the existing analyzeChan and wave.DetectWithScale
kernel, and publishes a separate versioned JSON geometry report. No fake
archive identity, archive/Pine context, live indicator state, signal, alert
or paper-account execution. Exact raw price provenance remains in the
checkpoint/projection; native float64 prices are a lossy numerical boundary.
Volumes larger than 2^53-1 are refused; finality and coverage remain unknown.
No inferred close: any unknown/non-elapsed/non-1m/overlapping boundary makes
Wave unavailable; Chan is retrospective geometry. Engine configuration,
actual executable digest, wave algorithm and exact projection identity are
bound to the output.

A new refresh clears the current result and cancels the previous request;
consumption is serialized, and final adoption is guarded by both the Store
projection lock and the request identity. Native numerical kernels are
synchronous and do not support immediate mid-kernel cancellation; cancellation
is checked between stages and before publication. current returns a copy only
while the identity remains admitted, not an immutable promise of future
freshness. Owner must not bypass the controller's exclusive consumption and
factor selection. Every successful batch rebuilds the full range, even when
unchanged; no incremental computation, persistent report reuse or performance
claim. No automatic scheduler, CLI or GUI hookup in this stage. Caller
provides factor bytes, explicit scheduling and cancellation; the caller
must not mutate input bytes during refresh.

Shared numerical kernel preserves offline report behavior. Main-package
tests exercise native archive geometry parity on a synthetic path, revision
rebuild, factor identity change, stale publication after cancellation, unknown
close and oversized volume. Existing Linux core-package CI does not execute
main-package tests; Windows full-module CI is the native integration gate.
No real provider requests, default feed changes or new dependencies.

A separate channel-synchronized supersession regression holds an initial HTTP
snapshot request until a second refresh cancels it. Only the newer config
may publish; the cancelled snapshot must not create a checkpoint. No timing
sleeps. The test requires the native main-package CI gate.
