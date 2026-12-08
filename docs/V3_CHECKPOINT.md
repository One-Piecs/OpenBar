# V3 durable consumer checkpoint (experimental)

OpenStore(dir, dataset, interval, maxBars) explicitly binds one existing
trusted private directory to one canonical raw 1m dataset and range. The
directory must be exclusively owned by a single Store instance/process.
The fixed v3-checkpoint-v1.json slot contains the schema version and SHA-256
of the exact JSON state bytes: all rows, decimal prices, int64 values,
nullable finality, event cursor, random store epoch, generation and resync
marker. No bearer token, provider session or analysis report is persisted.
Maximum record 16 MiB including base64 overhead, not a process/total directory
memory limit. Corruption, identity mismatch and I/O failures are errors,
not cache misses. A corrupt slot requires explicit operator recovery outside
this API; even replace=true refuses to overwrite it.

Step(ctx, client, replace) serializes one bounded operation. The first call
loads a pinned snapshot; subsequent calls resume the persisted cursor, applying
one validated page. A returned replacement has already been saved (unless
an empty page changes nothing). Out-of-range changes advance the cursor
without changing analysis generation. Any in-range revision/observation,
explicit full replacement or recorded cursor expiry advances generation.
HTTP 409 from Poll persists NeedsResync before returning ErrResync; later
steps refuse further polling until explicitly replaced. Replacement may use
a new database ID but must match the fixed dataset and range. No automatic
retry, backfill, refresh, cross-basis merging or quota use.

AnalysisIdentity is an epoch/generation guard only. Engines must also bind
exact config/build and must not publish on failed steps, during resync or
after generation changes. This is not yet wired into Chan/Wave/Pine. A fresh
directory gets a random epoch, but restoring old files/duplicating directories
is outside the single-owner contract. No claims of history, coverage or
causal replay. Checkpoint bytes preserve provider finality without inference.

Writes sync and close a private same-directory temporary file before rename.
No cross-process lock, directory fsync or guaranteed crash-atomic replacement
across all filesystems/Windows configurations. If interrupted, reload and
validate before publishing; missing/corrupt storage is not historical evidence.
Tests use synthetic httptest traffic only. CI required for platform acceptance;
macOS not part of the requested check. WebSocket ACK and native recomputation
remain future steps.

PublishIfCurrent serializes final synchronous publication against Step under
the same Store mutex. A reopened store requires a successful Step first.
Any failed Step closes the publication gate, including save failure and
generation exhaustion; the next successful Step can reopen it. An obsolete
epoch/generation cannot publish. The callback must not reenter Store or
schedule unchecked asynchronous publication. This is a caller-facing guard,
not integration into the actual OpenBar analysis engine. Existing published
UI state still needs explicit invalidation by its owner.

Production CLI writers now acquire the shared v3-owner.lock OS advisory
lease before opening a Store/Journal, held through the full session and
worker shutdown. No lock file unlink; OS releases on process exit. Direct
library callers must explicitly acquire and retain their own lease. Trusted
private local filesystem only; no protection against noncooperating writers,
old versions, or manual unlink/replacement. Read-only preflight remains
nonmutating; journal inspect/export reads a single validated snapshot.

## File commit fault matrix

Checkpoint and journal share one temp/write/full-length/sync/close/rename
helper. Tests inject create, partial write, short write, sync, close and
rename failures, verify the previous exact bytes and cursor survive, and
retry. Subprocess tests exit without defers just before or immediately
after rename; reopen checks the old or new complete state, respectively,
and OS owner lease release. A killed writer can leave an ignored temp file;
no automatic deletion of unknown files. These tests simulate process exit,
not power loss, filesystem corruption, remote filesystem semantics or a
parent-directory fsync guarantee.
