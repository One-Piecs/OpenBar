# V3 transport and resource boundaries

HTTP snapshot/revision and WS responses reject unknown fields, duplicate
case-folded JSON keys (including escaped spellings), invalid UTF-8, trailing
JSON and nesting beyond 32 levels. Registered factor input uses the same
wire decoder. Existing persisted envelope format is unchanged. HTTP response
headers are capped at 64 KiB; response body limits remain 2 MiB (factor 1 MiB).
The body cap applies after automatic HTTP decompression. Cursor length and
hex length are checked before splitting/decoding. No redirect/proxy/DNS.
Malformed inputs return no publishable state; WS does not ACK a rejected
page. Only explicitly classified transport interruptions retry. These are
local trusted-owner endpoints, not a general untrusted internet API.

## Cross-repository contract scope

The pinned Hub commit 4edf7754a960dd3a9ce13ab0cfce4938e574afc5 generates
synthetic HTTP payloads using actual SQLite stores and handlers. The existing
Linux/Windows wire gate exercises both latest-only Store and the independent
Journal: identical input digest before/after correction, explicit local
factor admission, release/reacquire of owner lock, journal resume, immutable
historical boundaries, timeline validation and exact read-only export.
This is replay of actual serialized HTTP responses, not an end-to-end live
Hub process or real market-provider test; WS protocol tests use local peers.

## Resource accounting

| Resource | Current limit |
|---|---|
| HTTP snapshot pages | 64 per load, 256 observations/page |
| HTTP revision page | 256 events |
| WS page | 128 events |
| HTTP connection | 2s dial; 5s total request; 2 connections/host |
| WS session | 25s; 2s handshake/write; 8s read |
| WS batch | 8 sessions, 16 successful local ACKs |
| Retained rows | 10000 |
| Range | 31 days |
| Factor record / bands | 1 MiB / 4096 |
| Checkpoint | 16 MiB |
| Journal | 32 MiB, 128 records |
| Current workspace | explicit maximum 120 refresh batches |
| CLI operation deadline | 30s default, 4m maximum where configurable |

Limits are per request/owner/batch, not a global rate limiter or an RSS bound.
HTTP snapshot page count does not imply a whole-operation deadline when
direct library callers omit context deadlines. Production preview and
capture CLI use bounded contexts. JSON token validation and typed decode
both allocate; no measured memory/latency SLA is claimed. Journal commits
rewrite the full record, potentially up to 32 MiB each, and read/replay is
linear in retained records with repeated projection/validation work.
The journal is a short bounded research capture, not an always-on archive.
No eviction, automatic compaction, rolling factor coverage, or arbitrary
historical availability. Orphan temp files after process exit are not
automatically removed; owner must monitor filesystem capacity. No provider
sync or real quota usage in these tests.
