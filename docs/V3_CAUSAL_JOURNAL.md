# V3 causal event journal (stage 1)

This is a separate opt-in HTTP/WebSocket library consumer, not the existing Store,
CLI or GUI. OpenJournal takes a trusted existing exclusive directory, fixed
dataset, range and max rows. It refuses a directory with the ordinary latest
checkpoint. No automatic capture, migration, provider access or new dependency.

One checksummed versioned file is the cursor authority. It contains an initial
fully validated pinned snapshot, exact decoded revision pages (including
out-of-range events), explicit factor selections and cursor-expiry markers.
A snapshot replacement resets factor admission and starts a new observation
boundary, not reconstructed missing history. All state is replayed from the
file on reopen. Atomic temp/sync/close/rename has the same platform limits as
Store (no directory fsync or cross-process lock). Bounds: 128 records, 32 MiB,
10k rows, existing per-request limits; fail closed, no eviction/truncation.
This is not a general purpose long-running journal.

A local ObservedAt sample is taken after receipt and before validation/durable adoption.
It is NOT a commit/publication timestamp. Sequence is the causal authority,
including same-ms entries. Backwards clock or future Hub receipt is refused.
A page is one atomic observation boundary; individual ordered events within
it are retained but no fictional individual OpenBar availability times are
assigned. An empty page is still a recorded boundary. Non-resync transport
failures create no record and imply no continuous observation guarantee.
Explicit selection records local factor admission; old Hub registration is
not enough to use it before selection. Each replay projection conservatively
uses the entire frame's ObservedAt as local availability bound. No wall-clock
as-of query or signal replay is claimed.

ReplayJournal requires independently pinned exact bytes and validates the full
transcript. Sequence 0 selects the last record; nonzero selects one one-based
logical boundary. No later correction modifies an earlier frame. If the
selected factor cannot project later raw rows, projection is unavailable;
raw state remains retained. Resync marker clears projection; replacement never
backfills the gap. Native replay CLI and research UI remain separate tasks. No changes to normal Store publication.

Regression tests cover same-ms sequence boundaries, old factor admission,
revision/restart, factor replacement, resync gap, explicit snapshot reset,
failed append, backwards clock, corruption, capacity and suffix validation.
Ordinary Store also refuses an existing journal file in its directory.

## WebSocket capture

CaptureWS requires initialized journal and admits 1..8 sessions / 1..16
local ACK writes. Every received page, including empty pages, gets a
ws_revision_page record; replay checks the 128-event WS limit rather than
HTTP's 256. Commit the full record before ACK. On lost ACK reconnect from
committed cursor, not previous acknowledgement. Save/validation failure
stops immediately, sends no ACK, does not retry. Partial committed pages
remain replayable even if the batch fails. Resync records a gap. The local
ACK write is not evidence of server receipt; file sync/rename durability
limits remain unchanged. No current publication from journal.

## Explicit capture CLI

Run from work/. Create a private existing directory (single owner), then
initialize with --v3-journal -journal-dir DIR -allow-persist -symbol AAPL.US
-scope SCOPE -from-ms START -to-ms END. All four dataset/range values are
required for initial capture, max-bars defaults to 10000. The initial
snapshot does not select a factor. Subsequent invocations recover the
fixed identity/range/cap and reject conflicting overrides. Default action
http captures one snapshot/page. -action ws consumes a bounded batch
(default one session/one ACK). -replace is explicit HTTP only.
-action factor -allow-persist -hub-factor selects from the authenticated
Hub, or use -factor-record and -factor-sha256 for an independent local pin.
No implicit factor selection, or provider sync. -action inspect prints a
status and exact journal digest without mutation/network. -action export
writes exact journal bytes to stdout, digest to stderr; redirect ONLY to
a different file, never the journal itself. Capture errors return nonzero;
inspect separately to recover any partially committed prefix or gap.
No interprocess locking, automatic loops, or live provider calls.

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
