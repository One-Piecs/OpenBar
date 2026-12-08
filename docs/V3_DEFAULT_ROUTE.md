# Default Hub V3 route — initial snapshot-only integration

Default (absent HubV2) selects V3 for ordinary US/HK/CN Hub market routes
unless HubOff explicitly disables Hub. CN is rejected by current V3 contract.
Other exchanges unchanged. Data settings offers explicit legacy V2 rollback.
V3 uses OPENBAR_V3_HUB_URL (default http://127.0.0.1:44131) and LB_HUB_TOKEN,
not saved V2 credentials or embedded OAuth.

For US/HK select regular 1m; disable US extended hours. Start an authorized
local Hub cache with registered factor service. Ordinary chart opens one
bounded cache-only snapshot of the registered factor range (up to seven
days, latest 1000 rows). No historical paging, rolling range, quote/metadata/
news endpoints, live stream or implicit raw/factor-1/V2 fallback. Missing
factor, unsupported interval or empty cached rows yields a visible error.
The ordinary chart polls /v3/revisions every 30s for at most 120 rounds, up to four pages per round. It retains the exact factor pin and fixed range; no moving coverage or new factor selection. Only a fully drained, validated revision batch replaces the whole projection. On a gap, malformed response or drain exhaustion, clear the displayed projection and require reopening. On poll budget exhaustion, retain the last cache snapshot with an explicit source status. Dedicated V3 workspace remains revision-aware.
No provider sync or OpenBar checkpoint persistence; no assertion of complete
coverage or historical availability. Legacy live forecast and Wave snapshot
writes, chart bootstrap alerts, automatic trading and strategy webhooks
are blocked for V3 snapshots. Ordinary chart analysis is retrospective;
use dedicated research modes for pinned geometry. This is not yet full V2
feature parity. Existing released executables are unchanged.

## Intraday aggregation and WebSocket transport

Supported intervals: 1m, 2m, 3m, 5m, 10m, 15m, 30m and 1h. Project each source minute with the pinned factor before aggregating. Larger buckets require every aligned minute and exact close boundaries at or before observation time. Incomplete buckets (including partial session edges) are omitted; no gap fill or provider-finality claim. No daily/weekly/monthly inference. Default remains HTTP revisions. Set OPENBAR_V3_REVISION_TRANSPORT=ws before startup to use bounded WebSocket drains instead. One session per round (25s, up to four pages, 128 events/page); ACK after validated in-memory adoption, not disk persistence. Failed ACK, malformed page, gap or incomplete drain fails closed, no HTTP fallback. The UI adopts only the fully validated projection after the drain. Reopen explicitly to refresh the factor/range. This remains cache-only, not a real-time quote stream.
