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
Reopen the chart to refresh; dedicated V3 workspace remains revision-aware.
No provider sync or OpenBar checkpoint persistence; no assertion of complete
coverage or historical availability. Legacy live forecast and Wave snapshot
writes, chart bootstrap alerts, automatic trading and strategy webhooks
are blocked for V3 snapshots. Ordinary chart analysis is retrospective;
use dedicated research modes for pinned geometry. This is not yet full V2
feature parity. Existing released executables are unchanged.
