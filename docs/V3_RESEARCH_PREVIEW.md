# Explicit V3 research preview CLI

From work/, run with the owner's LB_HUB_TOKEN in the environment:
go run . --v3-research-preview -hub http://127.0.0.1:44131 -checkpoint-dir
<existing-private-dir> -allow-persist -factor-record <trusted-record.json>
-factor-sha256 <independent-sha256> -symbol AAPL.US -scope <owner-scope>
-from-ms <inclusive-ms> -to-ms <exclusive-ms>

The command is a single bounded operation, before the normal application
lock/settings/owner startup. The caller must establish retention permission
and exclusive ownership; -allow-persist explicitly authorizes saving raw
observations and cursor to a private directory. No token flag or token in
the report. Only canonical raw US/HK regular 1m longbridge/date-v1.
Factor file, independent digest, interval, registration and config checked
before network consumption. First call initializes snapshot; later calls
resume HTTP polling. Explicit -replace replaces a valid checkpoint; no
automatic resync. To consume a bounded WebSocket batch on an initialized
checkpoint, set both -ws-sessions (1..8) and -ws-pages (1..16); incompatible
with -replace. Optional -timeout (default 30s, max 4m), -max-bars and existing
Chan/Wave parameters. Context deadline is not a hard disk/CPU timeout.
Only version-2 current research JSON is emitted on success, no automatic
archive or cache report writes. A failed report may follow successful
checkpoint commits; resume from saved cursor rather than replaying blindly.
No provider ownership, refresh, live settings, GUI, strategy or default
adjustment changes. Synthetic CLI tests exercise preflight and resume,
not actual authorized data or provider quota. CI pending.

## Simplified launch

The owner may set OPENBAR_V3_FACTOR_FILE and OPENBAR_V3_FACTOR_SHA256 once
(or pass the equivalent flags). Omitted/empty symbol, scope, from-ms and
 to-ms are derived only from the independently pinned registered factor
record. Default interval ends at the record's anchor and covers at most
seven days; it is not a rolling wall-clock window. Explicit mismatches fail
before network access. Default hub is http://127.0.0.1:44131. Omitting
checkpoint-dir creates a dataset/range-specific directory below the OS user
config directory OpenBar/v3-checkpoints using 0700 creation mode; existing
explicit directories are never created automatically. Owner must ensure
privacy and exclusive process ownership (not an interprocess lock).
No factor discovery or invented factor; the record and independent pin
are still required. With these and LB_HUB_TOKEN configured, run:
`go run . --v3-research-preview -allow-persist -symbol AAPL.US`.

## Authenticated local Hub factor lookup

When neither local factor file nor digest is configured, the explicit V3
entry with -symbol obtains one registered record from GET /v3/factors on the
same loopback Hub using LB_HUB_TOKEN. The Hub owner must have enabled its
factor service and supplied real registered evidence. No fallback to an
invented factor, provider sync or V2 history. Partial local configuration
fails; a local record retains independent pin validation. The exact response
bytes are checked against X-Factor-SHA256, canonical basis, symbol, scope,
interval and registration time. The Hub digest is not independent evidence;
trust is the authenticated local owner. Report factor_origin distinguishes
 authenticated_local_hub and independently_pinned_file. Record is selected
once at launch, not on every refresh; reopen to select a newer record.
With Hub configured: go run . --v3-research-preview -symbol AAPL.US -allow-persist

## Factor-only startup preflight

Use `go run . --v3-research-preview -symbol AAPL.US -check` with the owner
LB_HUB_TOKEN. This performs factor discovery or local pin validation and
resolves the dataset, interval and intended checkpoint path. It does not
require -allow-persist, create or open a checkpoint, compute geometry, or
call snapshot/revisions/sync. market_checked is always false: success does
not prove cache coverage, path writability or owner exclusivity. No factor
payload or token is printed. Normal operation still requires -allow-persist.

The dedicated V3 cross-repository wire contract workflow checks out Hub
commit 4edf7754a960dd3a9ce13ab0cfce4938e574afc5, generates exact synthetic
HTTP responses through actual SQLite stores and handlers, and consumes them
with OpenBar on Linux and Windows. It verifies factor digest, resolved
identity, snapshot projection, restart, correction and generation changes.
This is wire compatibility, not a live provider or entitlement test.

Production CLI writers now acquire the shared v3-owner.lock OS advisory
lease before opening a Store/Journal, held through the full session and
worker shutdown. No lock file unlink; OS releases on process exit. Direct
library callers must explicitly acquire and retain their own lease. Trusted
private local filesystem only; no protection against noncooperating writers,
old versions, or manual unlink/replacement. Read-only preflight remains
nonmutating; journal inspect/export reads a single validated snapshot.
