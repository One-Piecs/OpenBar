# V3 WebSocket revision consumer (bounded batch)

ConsumeWS on an existing initialized Store connects to the cache-only
/v3/revision-ws endpoint with lbh.revisions.v1 and the last durable cursor.
Uses the existing direct coder/websocket dependency, explicit loopback HTTP
transport, bearer header, no Origin or redirects. Snapshot initialization
and cursor-expiry replacement remain explicit Step operations.

One invocation serializes against Step and PublishIfCurrent under the Store
mutex. At most 8 sessions, 16 acknowledged pages, 25 seconds per session,
128 events per page and 2 MiB per message. Dial/read/write timeouts are
2/8/2 seconds; transport-only reconnect backoff starts at 250 ms and caps
at 2 seconds. Callers should supply an overall context deadline. Disk I/O
and mutex waits are not hard real-time bounds. No producer queue or background
worker. HTTP 409 and explicit resync messages persist NeedsResync; no silent
snapshot replacement. Malformed pages, capacity errors and save errors are
fatal to the invocation. No retry of an ambiguous persistence failure.

Validate the complete page, increment analysis generation for in-range
changes, save state and cursor, then ACK the exact cursor as a plain text
message. If ACK is lost after save, reconnect with the saved cursor, never
the last ACKed cursor. An unchanged empty page needs no write. ACK writes
are not proof of server receipt or crash-durable directory metadata.
WSStats separates committed changed-cursor pages from locally written ACKs.
Only successful completion of the requested ACK budget reopens the publication
gate. Errors return no replacement state; already committed pages remain
available on disk. On any failure the owner must invalidate any displayed
analysis until a later successful Step/batch. This bounded batch deliberately
does not publish intermediate UI results or run analysis in the socket loop.

Synthetic protocol and fault tests cover ACK ordering, lost ACK recovery,
save refusal, 128-event page semantics, explicit resync, exact handshake.
No default selector or provider access. No new dependency. Native live
workspace, factor projection and causal event replay remain separate tasks.
Full Linux/Windows CI required; macOS not checked per project policy.
