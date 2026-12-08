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

## Explicit provider quote display

The existing live Hub /v3/quote endpoint calls the provider, unlike the history cache. Set OPENBAR_V3_ALLOW_QUOTE_PULL=1 only with owner authorization. The ordinary watchlist and inactive tab strip can display US/HK quotes in a separate map; no raw quote is joined with adjusted bars or fed to alerts/order/strategy/protection code. At most 32 canonical symbols per batch, one attempted pull per minute and 30 attempts per process (watchlist changes do not reset the budget). No retries after HTTP/protocol failure; no automatic fallback. Event and receipt age must both be <=90s. Unknown/extended session never supplies a regular change percentage, and quality stays unknown unless the wire says otherwise. Row tooltip carries quality/session/event time. No chart-header, SSE push or A-share quote integration yet. This local throttle is not the provider quota; other clients are not covered. CI uses a synthetic HTTP server only.

## Local history paging and chart quote display

The full bounded projection (at most 10000 source minutes) is retained once per shared feed. The chart initially reveals the latest 1000 output rows; local paging reveals earlier rows from the exact same projection without network requests. Revision publication preserves the previously revealed start where possible and replaces every revealed bar. It does not expand the pinned factor interval or join a different snapshot. Chart header, detail and active tab strip use a display-only price: recent authorized raw provider quote if available, otherwise the adjusted cached close, with no percentage inferred by mixing them. Source/session/quality/time is shown in detail and header tooltip. This does not authorize an execution quote. Existing raw quote/alert maps remain unchanged. SSE and true server-side history expansion are still pending.

## Explicit SSE quote display

Set OPENBAR_V3_ALLOW_QUOTE_SSE=1 to subscribe to only the active US/HK chart symbol, instead of batch pulls (SSE takes precedence if both are enabled). The client uses a maximum of four session starts per process, one concurrent session, minimum 60s between starts, 4-minute session limit, two sessions per watch context, 10000 events/session and bounded strict SSE parsing. Only clean end or local deadline can retry after 60s; malformed data or HTTP rejection stops. No implicit pull/V2 fallback. Active chart changes cancel the old watch and clear display data. Quotes remain display-only; no execution, candle mutation or indicator alert. Quality is not inferred. Cross-repository quote/SSE transcript is produced from the actual Hub Handler with a fake provider at 143cdd7b86b93598128bad34c13de71323d6cc47. History wire behavior is unchanged; existing release provenance pins are historical.

## Explicit wider cache history window

Set OPENBAR_V3_HISTORY_DAYS to an integer 1..31 before starting OpenBar (default 7). The initial cache snapshot covers at most that many elapsed days ending at the registered factor record's end, clamped to its start. Invalid settings fail before any network request. All pages share one snapshot cursor and one factor SHA-256; the entire range is adopted only after successful bounded load and projection. Existing 10000-source-row and 64-page limits and 30s operation timeout remain; any over-limit or incomplete response fails closed. Local paging reveals the resulting projection. No automatic provider sync, new factor selection, merging of separate ranges, or completeness claim. Reopen after changing the setting or factor record. Daily/weekly/monthly bars still need a separate period-specific raw/factor/calendar contract; minute data alone cannot establish whole-session coverage.

## Native daily chart (1d)

Daily charts request period=1d from both the factor route and snapshot/revisions routes. They require an independently registered native daily factor record and cached daily observations; no minute factor substitution, minute-to-day aggregation or provider fill. The default daily elapsed window is 31 days (explicit OPENBAR_V3_HISTORY_DAYS overrides it); minute default stays 7. Source timestamps and unknown provider finality are preserved, and no complete trading-session or calendar coverage is asserted. Research preview/store/journal and native research geometry remain minute-only. Weekly/monthly, extended sessions and A-share charts are still unsupported. Hub contract pinned to 764a5764bf283391b08e3b3d637ae5c1a7046b0a; the actual SQLite/HTTP daily fixture verifies a separate factor digest and a revised daily bar. All producer data in CI is synthetic.

## Long native daily cache window

Set `OPENBAR_V3_DAILY_HISTORY_DAYS=1..730` to explicitly select a wider native daily window, overriding the general history setting only for 1d. Default remains 31 days (or the explicitly set general 1..31 day value). Hub permits 730 elapsed days only on raw regular daily GET /v3/snapshot. Other cache and provider sync routes retain 31-day bounds. A single pinned factor and snapshot cursor span all pages. The multi-page synthetic contract inserts a newer revision between pages, verifying that the original pinned view stays unchanged. No coverage claim or automatic history acquisition. Weekly/monthly native SDK enums exist but the date-source returns unknown close boundaries; a factor crossing a long-period bar cannot safely be assumed uniform. Those periods remain disabled until period-specific boundaries and factor semantics are verified. Hub source pin: 2eb57f452fb4d016246c801aced8126639b99144.

## Conditional native weekly/monthly cache

1w and 1M now use independent native raw datasets and period-specific factor records. Both default to a 730-day elapsed cache window; `OPENBAR_V3_DAILY_HISTORY_DAYS` also explicitly overrides their window. No provider collection is enabled. Every native long-period bar must have an owner-supplied explicit close boundary, receipt at or after close, no overlap and full containment in a single factor band. The client refuses the entire projection on missing/crossing boundaries, including revisions that invalidate a previously displayed bar. Provider finality remains unknown; the owner is responsible for actual calendar and factor authority. Existing minute research modes remain minute-only. The provider date-source currently does not supply these boundaries, so real-data readiness remains conditional on separately authorized boundary-verified cache population. Synthetic wire tests are not market/calendar evidence. Hub pin: 3972df62f1ed4a53f1443287ac9155443e737536.

## Conditional Shanghai/Shenzhen ordinary stock charts

The ordinary V3 chart supports canonical six-digit .SH/.SZ stock codes for the existing OpenBar Shanghai/Shenzhen routes. UI mapping admits SSE 600/601/603/605/688 and SZSE 000/001/002/003/300/301 code families and rejects known indices and other families. These are conservative routing rules, not an authoritative security master. Explicitly authorized quote pull/SSE display can use the same stock mapping, with unchanged budgets and execution isolation. A separate synthetic SQLite transcript per exchange proves symbol-specific factor pin, snapshot, revision and rejection of another stock's factor; no provider acquisition or market/calendar completeness is claimed. The existing US/HK-only minute research preflight/store/journal/geometry boundaries remain. Real A-share use requires actual independently authorized raw observations and factor records. Hub pin: b34469a7412739469001218a66d96eb54bde4dbc.

## Conditional US extended-session chart cache

The existing ETH toggle selects the independent raw US 1m session=all dataset and matching registered factor record. RTH selects session=regular. Native 1d/1w/1M always use regular; non-US remains regular. The feed keys already separate ETH/RTH. No auto-fallback, session synthesis or provider acquisition. Existing complete-minute aggregation applies; the UI labels coverage unknown. Legacy research remains regular-session only. Cross-repository contract uses same-symbol regular/all datasets in one SQLite store and verifies factor isolation and revisions. Real use requires an independently authorized session=all raw cache and matching factor record. Hub pin: cd412d34547cf4f5fe4730c095747a5b51ababfc.

## Read-only deployment doctor

Run `OpenBar --v3-doctor` to check authenticated configured V3 capabilities. Use `OpenBar --v3-doctor -symbol US:AAPL -interval 1m -session regular` to additionally validate one exact factor and snapshot using the ordinary chart projection. `-session all` is only US intraday. `-hub` overrides the loopback endpoint, token comes from LB_HUB_TOKEN only. JSON status distinguishes configuration-only, missing factor service, invalid/unavailable factor or snapshot, empty cache and readable projected cache. Nonzero exit on failed checks. No quote/SSE/sync, raw history output, disk checkpoint, or ordinary GUI startup. No provider entitlement, freshness or coverage claim. This requires the new Hub capabilities route at 2525674af7521b1ebc85b59cc314d01b1c09a710.

## Explicit raw history acquisition

`OpenBar --v3-sync -allow-sync -symbol US:AAPL -scope local-scope -period 1m -from-ms FROM -to-ms TO` is a one-shot authorized provider/cache mutation, not ordinary chart loading. Specify real integer millisecond bounds (maximum 31 elapsed days, no future endpoint). Only regular raw 1m/1d acquisition is enabled; existing long-period/all-session caches are not automatically populated. Requires a Hub capability response with explicit_sync, local_quota and sync_scope_guard and the expected scope header. Max age defaults to 300 seconds; priority defaults to interactive (optional prefetch). No automatic retry; page-budget and 429 responses preserve validated receipts and exit nonzero; even a 200 with unverified coverage is not a success exit. Transport failures may leave committed pages. Use --v3-doctor separately after supplying an authoritative factor record; sync never invents a factor or promises coverage. The CLI emits JSON receipts, not raw prices, and uses only LB_HUB_TOKEN for authentication. Hub producer pin: 2e4db96e5cf89da34cd5967973b47fbe8d77a927.

## Opt-in empty-cache automatic fill

Only the shared ordinary chart loader can trigger an automatic fill, and only after a successfully validated empty raw snapshot and factor record. Set OPENBAR_V3_ALLOW_AUTO_SYNC=1 and OPENBAR_V3_AUTO_SYNC_SCOPE to the exact authorized owner scope. Regular 1m/1d only; at most the last seven elapsed days of the pinned range. No factor selection change, future requests, inferred gaps in nonempty caches, retries or periodic acquisition. One process-wide active attempt, four attempts per process, 60 seconds minimum between starts, same dataset/range admitted only once; identical concurrent attempts join, different active keys are rejected. Hub persistent quota, scope guard and coalescer still apply. A validated partial receipt with committed pages permits a new cache-only snapshot under the same factor pin and original requested interval; no coverage claim. Doctor, research and direct Klines calls remain read-only. Explicit sync remains available for other ranges. This does not solve missing authoritative factors or rolling range advancement.

## Evidence-based optional refresh of nonempty caches

In addition to OPENBAR_V3_ALLOW_AUTO_SYNC=1 and the matching owner scope, set OPENBAR_V3_ALLOW_GAP_SYNC=1 to allow one startup refresh of a nonempty regular 1m/1d cache. The authenticated read-only /v3/sync-plan uses persisted coverage, not inferred trading-calendar gaps; recent unknown evidence (24h max age) stays unverified but does not require immediate fetching. The client validates identity, range, age, sample time and subset semantics. Only a nonempty refresh plan can enter the same process-wide mutation gate, with the last seven elapsed days as a maximum. The server replans at admission. The original pinned range and factor stay fixed; on optional refresh failure the existing validated cache remains available. No periodic acquisition, automatic factor update or rolling-range advancement; a later factor record must be explicitly registered and chart reopened. This is not completeness verification. Hub pin: c87860f053c816554975a2a1fd5e31c3b2dc030e.

## Development CI runner policy

Development push/PR CI runs native Linux/Windows only; PR preview builds Windows only. The Ubuntu cross-compile still builds Darwin/arm64 and Windows/amd64 executables, including unsigned V3 candidate provenance checks. The Release workflow runs a mandatory native macOS vet/unit/UI/race gate before its existing signed macOS and Windows packaging and publication job. The release skip_tests input does not bypass the macOS gate. No native macOS runner is needed for ordinary development verification. Historical release tags/branches remain unchanged.

## Opt-in read-only factor rollover

Set `OPENBAR_V3_ALLOW_FACTOR_ROLL=1` to check the owner-selected factor record once per ten revision polls (nominally five minutes, at most twelve checks per existing chart session). The default remains a fixed pin until reopen. A changed record must have the same dataset and source, a strictly higher registry ID, nondecreasing registration/knowledge times and covered endpoint. Resolve the configured rolling suffix strictly within that record, require overlap with the prior window, load a new pinned snapshot, reject database epoch changes, cursor rollback, missing or regressed overlapping rows, and validate the entire forward projection before adopting snapshot/range/factor/pin together. No provider calls or sync on rollover. On failure, retain the prior pin and mark the rollover rejected; the independent revision drain remains fail-closed. Research stores and journals remain pinned. Hub supports opt-in owner-admin online registration in persistent live mode. The existing exclusive lock stays held; use the online importer, not a second SQLite writer. If online registration is disabled, stop Hub for offline import and restart the same data directory; a transient disconnect may still require reopening the chart. This is not an authoritative factor acquisition mechanism or a guarantee of continuous live data.

## Online rollover wire contract

Hub producer pin: ebbd1f89b9ce9360b59e12730cd814dc45bafc59. The Linux/Windows cross-repository gate now consumes actual old/new SQLite-backed factor and snapshot bytes, generated after an authorized online admin import. The consumer verifies failed-candidate retention, atomic range/pin replacement and revision continuation from the replacement cursor. OpenBar only uses its ordinary read token; the admin token never enters its configuration. This is a synthetic contract, not real factor acquisition or a live market validation.

## Optional owner identity pin

OPENBAR_V3_EXPECTED_SCOPE pins the ordinary V3 raw dataset scope before snapshot load. Empty/unset preserves the original owner-selected scope behavior. Factor rollover retains that admitted dataset. Doctor additionally accepts -expect-scope, -expect-factor-sha256 and -max-bar-age-seconds; mismatches are explicit nonzero exits, and scope values are not included in reports. The elapsed last-bar-open age is not provider freshness or finality. The optional expected factor SHA is Doctor-only, not a persistent chart setting or automatic factor acquisition. Quote transport identity and trading remain separate.

## Current raw minute window default

For ordinary raw intraday charts, OPENBAR_V3_INCREMENTAL_RAW_ROLL is unset/1 by default and selects pinned tail plus bounded HTTP revision drain. Set OPENBAR_V3_INCREMENTAL_RAW_ROLL=0 before opening the chart for explicit full-window compatibility. Other values are invalid. The initial load still reads the complete cache window, and forward-adjusted/native charts are unaffected. Recovery is bounded and must preserve all observed rows and the tail cursor. See V3_HYBRID_REALTIME.md for the current contract; preceding sections describe historical implementation stages.
