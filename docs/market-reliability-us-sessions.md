# Market reliability branch: US session contract

RTH and ETH select data views, not quote transport. The embedded Hub opts in
to one US intraday SessionAll backing series. RTH subscribers receive only
regular rows; a short filtered cache is never returned as a complete page.

The Hub advertises candle_price_preview on reliable connections when unified
sessions are enabled. It validates the USMain board, calendar, timestamp and
session before sending a display hint. OpenBar accepts the negotiated hint
only for the current symbol/period/session and keeps it outside its Bar store.
A tilde on the forming candle distinguishes the preview. No open or volume is
invented. Indicators, replay, alerts and strategies use canonical bars only.
Missing buckets are not synthesized by this preview.

For a negotiated valid preview, the legacy quote-driven bridge is cancelled
and the shared chart recovery worker requests fresh K-lines, coalesced and
throttled to one request per series per 5–22 seconds. A small disjoint page
requests a full recent page rather than guessing continuity. The Hub enforces
the account-wide upstream limiter. Older or non-advertising Hub endpoints,
and native periods not covered by this preview, retain the prior adapter path.

The native overnight trade synthesis flag stays unchanged pending live
entitlement and complete tape validation. This work does not claim verified
overnight history, repair beyond the retained page, or OS wake coverage.
The old bridge remains as compatibility code until those cases are tested.
The branch does not modify main or publish a release.

Validation:
- Hub: `go test -count=1 ./...`, `go test -race -count=1 ./hub`.
- OpenBar: Market Data Correctness Gate and Linux core/race checks; Windows
  offline unit/UI suite; Darwin/Windows cross-compilation. No macOS runner.
- Live acceptance still requires pre/regular/post/overnight price and candle
  checks, a silent trade stream with a live quote stream, session transition,
  sleep/restore, and a multi-client quota test.

## Hub closed-candle audit

The embedded Hub checks shared US intraday closed bars against a bounded
vendor page. A negotiated candle_reconcile_hint feature permits
candle_reconcile_needed frames, which OpenBar validates by symbol, period,
reason and range before coalescing a full recent recovery request. The frame
is not a price or trading signal and does not disconnect the stream.
A matching reliable subscription ACK also stops the startup data watchdog:
market silence alone is not a transport failure. Periodic pulls and the
existing data watermark remain active. The Hub audit is currently detection
and cache invalidation, not an atomic trade-aggregator rebase.

## Bounded long-gap recovery

A disjoint full recent page records the old local tail as a recovery anchor.
Native Hub periods can retrieve up to five overlapping pages (45-second
client budget), without using fallback providers. Each earlier page must
contain the exact boundary of the later page; a missing anchor, duplicate
or nonprogressing page fails closed. This proves page overlap, not complete
vendor trade coverage. The old chart remains available, with History gap
status and automation blocked until a successful overlapping merge. Later
periodic checks retry. A denied history entitlement, undeclared cursor that
cannot overlap, custom interval, or larger gap remains unresolved, rather
than inventing a continuous history or deleting the old chart.

The same unresolved anchor is retried at most once per minute per shared
series, even if previews arrive every second. Non-Hub feeds retain the
original reconnect behavior.

## Closed-row revision consumption

Native Hub US intraday chart history now explicitly uses unadjusted prices,
matching the native candle stream; daily/higher history is unchanged. A
negotiated reconciliation hint can carry versioned, confirmed closed rows.
OpenBar validates their session, range and price basis, applies them only
inside the retained chart on a distinct historical callback, and still
requests fresh history for unresolved portions. Repairs never call the
real-time price/indicator alert handlers. Cross-provider corporate-action
basis equivalence (including Yahoo fallback) is not established by this
change and still requires validation.

## Short-gap integrity gate

Exact uncertain buckets are tracked in per-feed state outside the UI queue.
Known unresolved history disables automation and strategy webhooks through
the existing history-gap gate. A fresh page must contain the exact closed
row, survive the push watermark and have been requested after its close
plus 15 seconds before clearing that row. A notice received during the
query cannot be cleared by the older response. Unknown or overflow coverage
is sticky for the feed lifetime; reopening starts a new feed, not proof of
historical completeness. An ambiguous forming candle may still be displayed,
but is not deemed verified by this mechanism.

## Main chart provider boundary

The primary chart binds its seed, live stream and history paging to either
Hub or the original fallback Feed. A provider change requires a nonempty
replacement seed, not a merge of two price bases. A source-generation token
invalidates late callbacks and in-flight history/repair queries. Source
changes reset replay and automation authority; fallback is displayed as
degraded and is not eligible for automation. Old loaded history is replaced
only on a successful switch. This is outer-provider isolation, not a claim
that Yahoo's internal backup providers, compare charts, corporate-action
factors or auxiliary wave inputs have identical bases. Those need separate
validation. The public Feed interface is unchanged.

## Secondary provider isolation

Hub-decorated charts now distinguish Hub, primary fallback (Yahoo or
Eastmoney), and secondary fallback (Sina/other existing Yahoo backup or
Tencent). Primary fallback bypasses its internal automatic bar failover;
Tencent history is fetched separately, not prepended to Eastmoney history.
Each switch requires a nonempty independent seed and the existing source
generation boundary. The normal unwrapped Feed APIs are unchanged.
This does not establish equivalence of each provider's session coverage,
corporate-action factors, or volume. The secondary source may have fewer
historical bars or unsupported intervals; these are not fabricated.

## Compare and Wave data boundaries

Hub-decorated compare charts use the same independent seed/source transition
contract as main charts. Older pages and Hub repair results are fenced by
source generation; fallback legends are labelled. This is display-only.
Wave auxiliary requests pin the Hub instead of using implicit provider
fallback, with the current chart's adjustment basis for both daily and
hourly data. Shared peer data must have a matching basis and applied Hub
source. Known fallback charts cannot use an unverified multi-timeframe feed;
local analysis remains available. Source changes invalidate symbol caches.
Full Wave alert evaluation fails closed for an unverified chart source.
Injected test feeds and non-Hub routes retain their existing behavior.

Full Wave cache writes now check the input generation atomically with the
cache insertion. Known fallback and pending chart source transitions block
full Wave evaluation; peer snapshots are checked per cell, not merely per
symbol. A failed or empty replacement seed must never start a fallback stream.

## Chan source and history isolation

Chan structure and forecast caches include a full loaded closed-bar hash.
Asynchronous plans validate the cell, indicator, source token, replay
generation and closed-input hash before publishing or persisting results.
Hub plans and frozen forecasts use a separate adjustment-scoped namespace;
legacy records remain readable but are not resumed on the Hub namespace.
Unresolved history or a fallback source blocks forward plan/forecast
publication and frozen forecast advancement, not local structure drawing.
Replay substeps exclude the forming higher-period bar. Listed higher-period
Chan analysis remains unavailable until its data coverage is attested.
The scope identifies logical Hub provider and basis, not vendor endpoint
identity or a certified corporate-action factor revision.

Scoped Chan persisted checkpoints now retain the first time, count and hash
of the entire evaluated input window. A deep correction or unavailable old
prefix forces a plan rebuild or invalidates the frozen forecast, rather
than relying solely on its short tail. Legacy unscoped data keeps its old
resume semantics. Accepted plan persistence currently runs on the UI
commit path (bounded store, existing atomic file replacement); disk latency
should be included in native UI performance acceptance.

ETH compatibility publication and Hub preview takeover now share the repair
fence lock, so a bridge callback waiting at the transition cannot publish
behind the first managed preview. The bridge is retained for older Hub
endpoints and unavailable calendar/preview coverage; removal requires
real-session acceptance and a verified upstream history/trade contract.

The Chan prefix hash distinguishes an interior correction from ordinary
newest-bar changes/appends. The original tail-update regression test also
runs in the cross-platform Market Data Correctness Gate, rather than only
in native UI suites.

The adapter independently consumes the row-level ambiguous bit, including
legacy streams without a separate integrity notice. Ambiguous rows may
still be displayed but cannot assert closure, and ambiguous history is
rejected as a seed or verification page. Repeated notices advance the
integrity generation without repeatedly scheduling UI resets. Indicator
alerts pause for known unresolved history; price alerts remain on their
existing quote path. A verified recovery reseeds indicator state even
when the authoritative OHLCV is unchanged. This is conservative integrity
isolation, not proof of an exact forming-candle trade cut.

When history is known to be unresolved, bar-derived price alert fallback is
also suppressed. Independent quote-derived price alerts keep their existing
path. A provisional displayed close is not permission to fire an alert.

## Capacity and endpoint failure isolation

Hub subscription quota, queue saturation, rate limiting and known symbol
rejections remain scoped to the failed request instead of invalidating a
healthy resolver endpoint. HTTP 429 also preserves the endpoint. The
watch worker retries capacity failures no sooner than 30 seconds, using
fallback in the meantime; one worker returning cannot cancel other
symbols. This is not yet WebSocket multiplexing: the normal watch path
still creates one connection per supported symbol, and US reference-price
lookup remains a synchronous daily history call within that connection.
Both are known scaling costs, requiring separate acceptance before
changing the delivery path.

## Batched watch transport

Watch multiplexes up to 50 local ticker identities per socket, dispatches
by canonical vendor symbol, and keeps a separate exchange watermark and
reference state per ticker. A permission/symbol rejection bisects only its
group; a quota rejection first cools down for 30 seconds; rate limits do not
split. A member missing an initial valid quote after 20 seconds may use its
own fallback without tearing down the acknowledged socket. The first valid
Hub quote cancels that member's fallback. On an explicit stream gap the
group reconnects; other groups remain active. The batch is not an assertion
that an accepted subscription has a complete snapshot.

The Watch lifetime owns four asynchronous previous-close workers and at
most 1024 symbol reference entries. Missing reference is represented as
zero, not a guessed price. A successful reference enriches only the latest
quote for the same trading date, with no price alert replay. The cache is
shared across connection groups and reconnects within that Watch, not
across Watch restarts or the separate synchronous Quotes/FreshQuotes path.
The existing direct single-symbol diagnostic helper retains synchronous
reference behavior and uses the same decoder. No vendor API quota was
increased. Mock tests cover 480 symbols/10 sockets, blocked reference I/O,
missing initial seed, permission-rejection isolation and stale date rejection.

## Reference and resume batch isolation

The resolver owns a bounded in-memory reference cache keyed by endpoint,
authorization identity, resolver generation, symbol and trading date.
Watch and normal Quotes share the same in-flight reference fetch and four
network slots. Reference history is pinned to the endpoint that produced
the quote, without implicit endpoint fallback. FreshQuotes uses only a
cached reference, so history quota/latency does not block fresh prices.
Successful reference entries expire after six hours; failed lookups after
one minute, cancelled owners do not poison the cache. Direct feeds without
a resolver keep request/Watch-local caches. No credentials are logged or
persisted. Watch detects a replaced resolver endpoint on a frame or a
five-second check; a stale failure cannot invalidate its replacement.
This does not yet attest chart history across distinct Hub endpoints.

Focus/show/restore recovery uses at most three concurrent quote batches
within the existing 25-second budget, publishes partial results, and
rejects same-time or untimed concurrent changes. Watch replacement cancels
its previous recovery, and stale completion callbacks cannot clear the
new generation. These are deterministic fault tests, not native OS sleep
or live-account acceptance.

## Quote/candle display alignment (RTH and ETH)

The last price marker and existing forming candle use the same newest
eligible observation, even if the dedicated Hub preview is absent or older.
Explicit quote session metadata is independent of the reference price.
The quote-only path is display-only and is limited to applied Hub US
intraday charts, the matching session/current bucket, and unconfirmed
rows. Missing buckets request authoritative recovery at the existing
bounded cadence. Replay, maintenance, confirmed rows, volume and open
remain untouched. This does not claim exact trade-tape reconstruction.

## Preview eligibility and source generation

An invalid or out-of-session observation no longer suppresses an eligible
forming-candle observation solely because its timestamp is newer. Candidates
are validated before selection; a latest price equal to the canonical close
does not revive an older preview. The chart marker keeps the current bar
basis during pending provider changes and on fallback charts, and rejects
nonfinite quote values. The native offscreen regression includes RTH with
ETH both off and on, pre-market, post-market and overnight. These cases are
synthetic, not live venue or OS acceptance.

## Periodic watch quote reconciliation

Every live Watch socket schedules a fresh upstream quote batch every 30
seconds after its preceding audit, with at most three simultaneous REST
requests per Watch and an eight-second request timeout. The same fresh
response attestation as focus recovery is required; no cache hit, stream
hit, implicit endpoint failover or per-symbol REST fanout is accepted.
Each result is fenced by the socket lifetime, endpoint identity, member
revision and exchange time. A same-second response cannot replace a push
accepted during the query. Missing rows or failed queries leave existing
values and connections intact. A verified missing seed may also retire the
member's temporary fallback. Snapshot price changes and subsequent
reference enrichment are marked as recovery through the UI mailbox and
do not replay price alerts. The interval is conservative and not a hard
latency guarantee; multiple Watch instances still rely on Hub account-wide
rate limits. This does not prove tick completeness or quote-source
entitlement, and no stale badge is added here.

## Chart subscription status

The toolbar used to leave the chart in Connecting until a canonical Bar
callback, even if the reliable subscription was acknowledged and the
quote-only preview was already moving. The chart stream now reports
subscription readiness independently of OHLCV. ACK or an empty snapshot
can display Connected, awaiting candles; actual Bar delivery retains the
existing Live state, and stream exit reports Reconnecting. Provider and
source generation fences still apply. Quote-only previews do not create
bars, clear history integrity gates, or assert canonical data freshness.
This path is shared by local HTTP/WS and embedded Hub.

## Evidence-driven missing candle recovery and polling status

A chart source generation owns a bounded set of missing-bucket observations
from negotiated Hub previews carrying trade activity. These are not OHLCV
or evidence of a complete trade tape. An exact matching time/session row
removes an observation; a later bucket cannot clear an earlier one. After
a 15-second grace, Candles pending sync is shown and the existing history
uncertainty gate blocks automated chart signals. The shared recovery worker
re-arms its existing throttled pull on five-second checks while evidence is
pending, including after the last push. No elapsed-time-only inference of
missing bars is made during silence. The set is capped at 128; overflow is
conservative until a new source generation. Legacy quote-only observations
do not assert a missing trade bucket. This is not a full completeness audit.

An applied fresh tail change may display Connected, polling candles when
a native stream callback has not recently updated the chart. Integrity,
missing-bucket and provider-degraded labels take precedence. An old
historical correction does not claim current polling progress.

A historical stream row does not refresh the tail-push timestamp. When a
stream row resolves overdue missing-bucket evidence, the indicator-alert
baseline is reseeded instead of evaluating it as a new signal.

## Closed vendor snapshot precedence

A fresh attested recovery row older than the interval plus 15 seconds is
retained in a bounded, source-generation scoped closed-row fence (2048).
Later ordinary aggregation frames cannot overwrite it or replay its alerts.
A conflicting frame requests verification and marks the exact row uncertain;
identical repeated conflicts do not advance the verification cut indefinitely.
A new verified vendor pull or an explicit Hub closed-vendor correction may
replace the fenced row. Forming candles retain the existing live path.
Initial cache-first chart seeds request recent verification; reconnects use
the same attested recovery worker instead of merging a possibly stale ring.
The MUU regression is synthetic, not a captured vendor trace.

## Vendor-only native US intraday chart path

The primary OpenBar chart now opts into vendor OHLCV for unadjusted native
US intraday periods, including both RTH and ETH. Initial/switch seeds
request fresh upstream rows. The candle socket still supplies connection
state and activity hints, but its locally aggregated Bar, history correction,
and ambiguity frames do not write the vendor-owned series. The legacy
overnight quote-to-OHLCV bridge is not started in this mode. A quote updates
the independent price axis/watchlist and may trigger a pull; it cannot
rewrite the drawing's O/H/L/C/V. The existing one-per-feed recovery worker
is the only live chart writer. Active hints keep rearming short pulls for
120 seconds, using the existing 5–22 second throttle; quiet charts retain
the 60-second full-tail check. Fresh responses must be attested by Hub.
The status distinguishes vendor polling from stale vendor fetches, even
if the latest OHLCV is unchanged. A socket failure alone does not justify
fallback if a fresh vendor probe still succeeds.
Continuous short-tail changes may evaluate indicators; broad recovery,
history corrections and multi-bucket gaps reseed instead. Close-only
evaluation is bounded to a recent verified row, once per generation.
This deliberately trades tick-level candle motion for vendor snapshot
parity; quotes remain push-driven. This is a synthetic correctness rollout,
not a real-account comparison with the official app. Other chart periods
and providers retain their existing policy.

The vendor health timeout is 35 seconds with recent activity and 90 seconds
otherwise, and gates existing automated chart signals. A coalesced UI
health tick surfaces transitions even when requests fail. Historical seed
and recovery advance the alert close boundary without replaying closes.
Close verification evaluates indicator conditions and close-only calls
without rewinding numeric crossing baselines.

## Hub availability versus vendor snapshot readiness

A 1000-row fresh seed failure is not itself a provider failure. Primary
US vendor charts try smaller official pages (200, then 20) within a
bounded deadline; rate-limited or unattested responses stop the fresh
fanout. If fresh reads are unavailable but the ordinary Hub supplies
valid rows, the chart remains on Hub with a display-only pending seed
and the existing vendor-stale signal gate. A pending seed is replaced
wholesale by the next attested seed, never merged with it; older history
can be paged again. Pending retries are spaced at least 30 seconds.
A socket failure plus a failed fresh probe does not switch the chart
when the same Hub can still serve the series; the existing verified
chart is retained and may become stale. If both Hub paths fail,
normal fallback remains available. A scoped fresh HTTP 5xx does not
evict the resolver's endpoint; normal readiness checks still apply.

## Vendor tail progress and safe diagnostics

A successful fresh read is not proof that the upstream tail is current.
An eligible recent Hub quote past the vendor bucket boundary starts a
15-second divergence grace; repeated stale successful responses do not
clear it. A vendor row covering the quote time clears it, with no quote
OHLCV synthesis. The existing stale gate blocks signals and rearms the
short pull. The status tooltip shows provider, official last OHLCV/time,
quote timestamp and sanitized HTTP/vendor error code. Routine 60-second
history audits and Watch refreshes use low scheduler priority; focus,
short chart recovery and pending seeds retain high priority. This is a
progress diagnostic, not proof of equality with the broker's App feed.

## Independent official CLI parity check

The official longbridge-terminal CLI command uses HTTP POST
/quote/candlesticks, while Hub uses the protobuf WebSocket QueryCandlestick.
The official TUI uses Rust SDK candlesticks and merges by timestamp.
These are distinct paths; neither is assumed equal to the consumer app
without actual observations. Source: https://github.com/longbridge/longbridge-terminal
(src/cli/quote.rs, src/cli/quote_http/mod.rs, src/tui/kline.rs).

Capture both responses close together, using the same account, symbol,
period, adjustment and session. Example for the most recent US 1m rows:

```sh
longbridge kline MUU.US --period 1m --count 200 --adjust none --session intraday --format json > cli.json
curl -fsS -H "Authorization: Bearer $HUB_TOKEN" 'http://127.0.0.1:44130/v1/kline?symbol=MUU.US&period=1m&count=200&adjust=none&session=intraday&fresh=1' > hub.json
python3 tools/longbridge_parity.py --cli cli.json --hub hub.json --symbol MUU.US --period 1m --adjust none --session intraday --start 2026-12-09T11:00:00-05:00 --end 2026-12-09T11:05:00-05:00 --min-bars 5
```

The example window is the reported historical incident; use it only if
both captures cover it, otherwise use a recent common closed window.
For a historical incident use CLI history and a matching fresh history
capture with explicitly verified response provenance; the checker
currently requires the /v1/kline fresh envelope. Repeat with all for ETH.
The checker compares exact Decimal OHLCV, time and session, rejects
duplicates, cache/stream responses and invalid input. CLI capture
parameters are operator-attested because CLI JSON does not echo them.
Do not share credentials. A match only covers the requested closed
window, and cannot prove current candle or consumer-app parity.
No CLI binary is needed in production. Run synthetic tests with
python3 -m unittest discover -s tools -p test_longbridge_parity.py.

### Direct two-transport capture (new Hub required)

The Hub reliability branch now exposes /v1/kline/http-diagnostic. Its
explicit HTTP probe does not modify production candle selection or caches.
Run on the machine with the authenticated Hub, with its token in the
HUB_TOKEN environment variable (if required):

```sh
python3 tools/longbridge_parity.py --hub-url http://127.0.0.1:44130 --symbol MUU.US --period 1m --session intraday --recent 20
```

Repeat with --session all. Recent mode selects the union of safely closed
bucket times, so a missing tail on one side is not hidden by intersection.
The explicit window is reported; both-sides missing rows and consumer App
parity are not established. Alternatively use --http http.json --hub ws.json
with a specified window or --recent. The local capture disallows redirects,
proxies and nonlocal hosts; no token is included in its output. It uses two
low-priority requests, not continuous polling. Synthetic tests are included
in the existing Linux cross-compile job.

## Separate live forming-candle display

Native US vendor charts previously dropped every real-time candle frame
into a pull hint; the quote axis could therefore move much faster than the
candle. Actual Hub provisional candle frames now also populate one
generation-scoped, coalesced display row. The row is eligible only for the
existing forming bucket and matching session, with the vendor open and
previously observed extremes preserved. It expires after ten seconds,
on disconnect, on bucket close or a newer applied vendor response. It
never enters stored OHLCV, volume, indicators, or alert/strategy inputs;
the tilde denotes provisional display. The quote marker remains independent.
No quote-generated body, cached subscription snapshot or fabricated missing
bucket is used. Native vendor short-tail pull admission is reduced from
5s to 2s for 1m (longer periods remain bounded); Hub quota still applies.
This reduces display lag but is not proof of tick-level official parity.

## OHLCV ingress review and compact market status

OpenBar validates finite positive OHLC, coherent high/low and nonnegative
volume on Hub history and stream ingress. Exact duplicate rows are collapsed;
conflicting rows at the same normalized timestamp are rejected because Bar
cannot represent two sessions at one timestamp. Native US vendor mode also
validates the explicit session, including historical paging. Normal connected
healthy charts show Live, regardless of push/poll strategy; real reconnect,
provider fallback, delayed entitlement and uncertain data keep their warnings.
Tooltip contains the chart provider, resolver-selected tier (not per-row
endpoint attestation), update mode, canonical and provisional OHLCV and safe
failure detail. No credentials or network requests are made for the tooltip.

## Chart price and forming bucket alignment

The main candle-axis price and countdown now use the displayed candle close
and time for native US vendor mode. Independent latest Quote remains in the
watch/detail UI and diagnostics. This deliberately distinguishes quote price
from OHLCV instead of inventing trades. Unchanged vendor responses no longer
invalidate a received provisional row. An actual Hub forming frame for the
immediately adjacent bucket may be drawn in the existing right margin;
canonical history, volume, indicators and interaction indices remain unchanged.
If no margin is available, or no valid Hub frame arrives, the chart waits for
official data. No missing candles are fabricated. This is not a guarantee of
real-time quote/official candle equality.

### Compact status tooltip

The normal status tooltip shows only provider and selected route (plus
status when the toolbar is folded). Detailed OHLCV, timestamps, update
mode and sanitized errors are retained in the explicit chart context-menu
action Copy market data diagnostics. Nothing is copied unless selected.

## Unified visual candle sequence

The native US forming display consumes the entire Hub candle including its
provisional volume; compatible cumulative progress is not discarded just
because an older official snapshot arrived later. A socket inbox publishes
on the UI thread. Candles, price marker, countdown, volume overlay, VOL
pane, VPVR, visible extremes, time axis, session bands, OHLC legend,
comparison display and drawing/crosshair coordinates use chartDisplayBars.
A next-bucket frame is included in the same viewport, including zero
right margin. Provisional volume is marked by the candle/legend tilde and
never enters stored history or formal indicator/alert/strategy state. The
built-in VOL pane computes a separate visual copy of its canonical output.
Other indicator/strategy inputs stay canonical. An adjacent bucket is
not synthesized from quotes and disjoint missing buckets still require
recovery. This is not a full multi-bucket provisional ledger. Side detail
shows the chart source name; the compact toolbar tooltip remains intact.

The painter scopes a single immutable visual snapshot for its nested
consumers. Per-bar volume coloring uses the canonical historical prefix
without repeated copies. Cross-chart time synchronization uses the visual
source edge but persists canonical view offsets. The synthetic gate covers
zero right margin, crosshair, mapper, volume pane isolation and historical
viewport preservation.

## Realtime regression correction

The unified visual reader again uses the chart clock (as the old painter
 did); the Windows offscreen legacy and native Hub tests exercise actual
candle pixels in every US session. The socket publishes immutable forming
rows before the UI queue runs; a painter still pins a single display frame.
The forming row is held for its own bucket, until a compatible newer
observation, official correction, disconnect or bucket close, rather than
arbitrarily dropping it after ten quiet seconds. Independent HTTP and Hub
volume totals are not a cross-source sequence number: a compatible price
frame received after the changed vendor row's request cut can display even
if its provisional volume is smaller. Stored OHLCV and signals are not
changed. Embedded Hub now pins 002281b using Go module hashes captured from
CI run 48364130206; the one-time checksum job step is removed.

### First trade and pending seed responsiveness

An independently verified zero-volume vendor bucket may be a placeholder,
not a traded open. A valid same-session, positive-volume Hub forming frame
received after the changed vendor request cut may replace the whole visual
row, without requiring the placeholder's open or range. The canonical row
is unchanged. A pending cache-first bootstrap also permits eligible live
observations, while its formal data-quality and alert gates remain active.
Neither path creates a candle from a quote, changes finality, or adds vendor
requests. Positive-volume vendor rows retain the existing open/range gate.

### Forming frame rejection diagnostics

The copied chart diagnostic now reports the actual last received Hub
forming OHLCV, local receipt age, vendor request cut and the same rejection
reason used by the painter (no frame, wrong/closed/missing bucket, session,
open/range conflict, or vendor cut). This is local receipt age, not measured
exchange-to-screen latency. The compact tooltip is unchanged. Only flat
zero-volume vendor placeholders permit a first-trade open/range reset;
non-flat vendor rows retain their normal protection. No polling changes.

### Bounded consecutive provisional display

A provider generation retains at most eight actual Hub forming bucket
observations, using immutable publication. Display appends only the
contiguous validated prefix after the official tail; it can retain elapsed
missing rows for a bounded eight-period window while vendor history is
behind. It never overwrites an elapsed canonical row, fabricates missing
buckets or bypasses the existing recovery/alert gates. Every displayed
unverified row has a tilde; the legend uses the same per-row comparison.
Disconnect/provider replacement clears the chain. The ring does not add
requests or alter canonical history. Embedded Hub is pinned to 8a4159e
with module sums captured in CI 48367870324, license manifest updated.

### Consolidated display and recovery follow-up

Raw native intraday Hub symbols use the vendor policy, including unadjusted
HK/CN charts; forward-adjusted and custom periods retain their existing
matching query basis. Never mix an unadjusted push with adjusted history.
Actual positive-volume frames supply bucket evidence independently of quote
previews. Overdue evidence upgrades a short recovery to a bounded 200-row
read at most once per minute per source epoch. Chart resume is throttled
independently of watchlist quote recovery. Pure built-in indicator outputs
have a separate painter-local calculation/cache; structural and Pine inputs
and formal signals remain canonical. Receipt-to-painter measures matched
live frames only; it is not exchange latency or physical screen presentation.
Real-account parity, market-specific trading-calendar edge cases and native
window presentation still require deployment verification.
