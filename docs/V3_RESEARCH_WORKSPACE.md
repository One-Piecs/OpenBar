# V3 graphical research workspace (experimental)

Run the same explicit flags and LB_HUB_TOKEN environment as
--v3-research-preview, but select --v3-research-workspace. This opens a
separate native window without loading normal settings or live application
state. It performs one initial batch, then waits for Refresh once. Optional
-auto-batches (1..120) enables an explicit Start bounded auto refresh button;
-auto-interval (5s..1m, default 5s) is the delay after a successful batch.
Default auto-batches=0 disables auto. No overlapping workers or auto retries;
stop/error/close abort the sequence. -replace applies only to the first
attempt, and resync requires explicit reopening with -replace. WS mode still
requires an initialized checkpoint. The owner supplies a fixed range and
independently pinned factor record at launch, not an automatically updated
rolling range or corporate-action source.

The controller publishes native bars and report under one guarded adoption.
A separate V3 view uses the shared offline numerical drawing function without
constructing a fake archive identity. Candles, Chan pivots/pens/segments/zones,
Wave pivots, Fusion/Pine status, UTC labels, basis/input and generation are
shown together. Layer toggles and pagination are display-only. The model
clears its frame before each refresh and on error/stop/close, rejects late
results after cancellation, and redraws via mygo Window.Update. The UI may
retain the last painted pixels until the next frame; this is not a real-time
freshness guarantee. The last successful batch is shown during the interbatch
delay with an explicit status. Native compute and disk I/O cancellation is
cooperative; window close requests cancellation, not a hard join of CPU work.
No auto provider request, signal, trading, alert, default feed change or new
dependency. Initial GUI labels are English; localization is a later task.

Synthetic model/UI tests cover failure clearing, page navigation, cancellation,
late result rejection and no overlapping worker. Existing CLI tests continue
to cover the shared options and preflight. Windows UI CI is required; no
native GUI run or local gofmt performed in this change.

Additional regressions verify that copied native chart rows and report share
one generation across a correction, and stopping during an automatic delay
prevents the next batch without waiting for the configured interval.

The same simplified startup options as V3_RESEARCH_PREVIEW.md apply:
omitted/empty scope/range derive from the pinned record, checkpoint directory
may default to a dataset/range-specific user config directory, and factor
path/pin may be supplied via OPENBAR_V3_FACTOR_FILE/OPENBAR_V3_FACTOR_SHA256.
No automatic discovery or replacement of factor records.

If no local factor file/pin is configured, the workspace selects a registered
record from the authenticated Hub at startup. The selected range and factor
record remain fixed for that session. Reopening is required to adopt a newer
record. The Hub must have factor service enabled and actual evidence registered.

Production CLI writers now acquire the shared v3-owner.lock OS advisory
lease before opening a Store/Journal, held through the full session and
worker shutdown. No lock file unlink; OS releases on process exit. Direct
library callers must explicitly acquire and retain their own lease. Trusted
private local filesystem only; no protection against noncooperating writers,
old versions, or manual unlink/replacement. Read-only preflight remains
nonmutating; journal inspect/export reads a single validated snapshot.
