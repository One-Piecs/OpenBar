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
