# Hybrid realtime display and history calibration

Design reference: Wickline at 84084fb3a9820e333541427dc8409a743c0c230b,
public/js/chart-view.js applyTick / applyBars. Independent event paths are
valuable, but do not copy its cumulative-volume differencing or 15-second
OHLCV clamp into the durable V3 store.

This stage adds a raw quote minute **sample range** to the existing opt-in
V3 SSE display only. No new connection, requests, history writes or data
source selection. First/last and extrema are of observed samples, not trades.
No volume estimate, confirmed flag, derived Bar, price-axis mapping, factor
projection or analytical input. The chart header tooltip reports the range
only for a regular 1m non-replay chart with an accepted V3 projection;
it is separate from forward-adjusted candles.

Process every delivered quote before UI throttling, expire after 15 seconds
or at minute rollover, reject delayed/unknown-session quotes for this preview,
and reset on SSE session, symbol change or invalid ordering. Unknown quality
is allowed for clearly labeled raw samples, not real-time entitlement.
History remains entirely governed by the existing snapshot/revision/factor
admission. No local min/max rule constrains a historical correction.

Next stage: a separately projected provisional candle channel, only with a
validated factor basis and seed/stream handoff contract; reconcile actual
OHLCV against date-v1 history. Yahoo native WS and common multi-source
adapter require separate licensing/terms, session and completeness review.
This commit does not enable Yahoo WS, native Longbridge candlestick push,
full provisional candles or live desktop certification.

## Pinned price-axis sample overlay

Accepted regular 1m projections may publish an immutable quote-preview basis alongside the exact chart bars. This is not a candle or an analytical projection. Only a fresh matching symbol sample, newer than the last reference receipt, with minute and sample event covered by the same registered factor band and accepted checkpoint window, may be drawn. No confirmed same-minute overlay; no jump across missing minute labels. A neighboring minute marker is allowed only when its sampled time is inside that same checkpoint window. Apply the factor for display only. The range/last marker has an explicit Quote sample label, no volume, no autoscale, no change to mapping, alerts, replay or indicators. If the range is outside the current visible scale, omit it. Revoke basis on failed publication. Native SDK push and a true provisional candle remain separate tasks. Since factor records are retrospective (known_at >= interval end), a typical stale record will suppress the overlay rather than extrapolate.

## Default raw intraday policy

Ordinary V3 intraday charts (1m and derived 2m/3m/5m/10m/15m/30m/1h) now default to date-v1, adjustment none. The raw snapshot discovers the authenticated loopback owner's scope on its first page if OPENBAR_V3_EXPECTED_SCOPE is omitted; explicitly configured scope remains mandatory, and every later page, cursor and revision must match. No factor registry access. Default window is the last seven elapsed days (existing 1–31-day setting). When the current minute label exits the fixed range, load one new pinned local snapshot and validate the overlapping rows, epoch, receipt, finality and revision order before atomically switching; do not skip new labels by advancing an old cursor. This can cost multiple cache reads per minute, but no added provider calls. Existing 10,000-row/64-page caps remain; reduce history days if needed.

Raw 1m carries only explicitly supplied provider finality. Derived buckets require every aligned minute and a completed wall-clock bucket; unknown close_at is not inferred provider confirmation, and aggregated finality stays unknown. Quote samples remain separately drawn, same raw price basis, no volume, no ordinary bar append. A confirmed same-minute row cannot be overlaid; no jump over missing labels. Quote samples beyond the last cache cutoff are allowed only in the same or immediately following minute.

Explicit OPENBAR_V3_INTRADAY_ADJUSTMENT=forward retains the previous retrospective chart path and factor rollover. Doctor follows this default, with -adjustment forward for the old diagnostic. Existing day/week/month and independently pinned research workflows retain forward projection. Do not compare cross-day raw discontinuities or raw/forward cross-period analysis as a single adjusted price series without a basis-aware consumer. Legacy feeds unchanged. No real-market or desktop acceptance yet.

## Mixed price basis guard

Default V3 raw hourly plus forward daily cannot be passed to the same Wave multi-timeframe engine. Until a shared adjustment identity exists, the ordinary Wave indicator retains only supported current-period local results; MTF work/cache display is blocked, old pending results are invalidated, and Full Pine wave states are unavailable rather than silently mixed or falling back. Explicit retrospective forward mode retains its previous behavior; equality of independently registered factor anchors still requires separate verification. Interval-aware adjustment tags identify raw vs forward. Existing Chan higher-period analysis already excludes listed instruments; current-period Chan remains, and V3 avoids reading/writing legacy persisted Chan plans that lack a basis key. Independently pinned research workspaces and other providers are unchanged. This is a conservative guard, not an implementation of common-basis multi-period analysis.

## No-op rolling snapshot publication

A successful raw window rollover still uses the same full pinned read and overlap validation. If the complete raw observation set and actual published chart bars are identical, advance the internal checkpoint and update the separate quote basis without clearing indicator caches, replay or chart generation. Any raw revision/receipt/finality change, row addition/drop or derived bucket change takes the normal invalidating publish path. The finite polling limit revokes the quote basis and retains the displayed basis label. This optimizes recomputation, not HTTP/SQLite snapshot size; a bounded tail protocol needs separate cursor-consistency work.

## Independent provisional minute consumer

The offline lbh.provisional.minute.v1 handler is consumed by an isolated ProvisionalState, not by Checkpoint or generic chart merge. Authenticate the loopback request using the existing Client. Require exact reference dataset, distinct trade basis, explicit false certification flags, stream ID and epoch, monotonic retained range/as-of, exact decimal OHLCV and local revisions. Unknown older stream, revision conflict, dropped retained rows or transport failure revokes admission; a new owner-created state is needed for reconnect. Current-minute display eligibility requires a fresh receipt, adjacency to the raw reference tail and no history observation of that minute. History wins regardless of finality. No conversion to market.Bar, ordinary drawing, automatic poller or real subscription yet. Cross-repository CI consumes actual Hub HTTP fixture with waiting/active/revision/revoked transitions.

## Opt-in desktop provisional drawing

OPENBAR_V3_ALLOW_PROVISIONAL_DISPLAY=1 explicitly enables a bounded local GET read (5s cadence, at most 720 reads within the existing chart loader lifetime) for raw US regular 1m only. No separate goroutine or provider request; failure stops this optional path and clears the display ticket without failing history. The production Hub has not mounted the route. The immutable short-lived ticket is admitted against the exact worker checkpoint and compared again against the currently published history tail on the UI thread. Render a labeled amber outlined body and wick only on ordinary or hollow candles when the latest historical bar is visible and the marker fits the plot/scale. Suppress when replaying, transformed chart, wrong symbol/session/basis, stale, canceled, or same minute is already present in history. No price scale, volume pane, bar append, hit testing, indicator/alert/replay or generation changes. History publication clears the ticket; quote sample marker is fallback when provisional is not drawn. Real provider and desktop acceptance still pending.

## Provisional SSE display transport

The opt-in provisional display now defaults to SSE; OPENBAR_V3_PROVISIONAL_TRANSPORT=http explicitly keeps the previous bounded polling mode. No automatic fallback or reconnect. One process-wide active reader, at most four starts per process, four-minute lifetime and 240 full frames per connection. A separate loopback client and latest-state mailbox isolate historical polling from stream IO. Strict consecutive connection-local IDs, frame grammar and existing snapshot admission; EOF/error/revocation clears the independent display state, with the existing 15s paint-time expiry as a backstop. No history mutation or provider subscription. Real route remains unmounted. Full frames, not delta patches, are used to avoid base-version ambiguity. Also correct the history ticker factor-roll ordinal after the previous loop conversion.

## Yahoo native quote experiment

OPENBAR_ALLOW_YAHOO_WS=1 allows one independent Yahoo PricingData v2 WebSocket for an explicitly selected Yahoo US regular 1m shared feed (e.g. HubOff). Existing Yahoo HTTP history, 5s streaming poll, fallback, alerts and execution cache are unchanged. Decode bounded base64 protobuf messages using the existing protobuf dependency; require explicit event timestamp, ticker and price; absent proto3 marketHours is pre-market, not regular. Observe cumulative volume but never turn it into a minute volume or add it to HTTP bars. One active socket per process, at most four starts, four-minute lifetime, no automatic retry or fallback, no redirect. Fresh regular samples are separate labeled price markers, not candles; do not modify scale or data series. Source layout reference: Wickline 84084fb, no copied decoder code. Endpoint is unofficial; permission, reliability and actual message framing remain unverified. No live request in CI or this implementation turn. Offline loopback WS test and malformed-wire fixtures only.

## Yahoo HTTP / native sample arbitration

Direct Yahoo KlinesWithSource and StreamWithSource distinguish actual primary vs backup branch. The shared feed tracks a source-labelled tail and HTTP request-start time. Only matching Yahoo tail admits raw native sample extrema; backup, reconnect, missing provenance, stale event, or a gap greater than one minute suppresses the marker. Same-minute sample must be newer than request start (conservative UI exclusion, not a provider watermark). Next-minute marker still requires adjacent reference. Render a separately labelled range/last tick; never merge volume or price into history. For subsequent intraday HTTP polls, retain up to 128 returned tail rows rather than unconditionally dropping all but two; first poll still takes two. Concurrent legacy bootstrap/gap repairs now fill only labels still absent at adoption, protecting live updates; ordinary stream/reconnect remains the correction path. No provider requests added. Real Yahoo wire and desktop validation pending.

## Shared display-only admission and bounded quote delivery

Yahoo and V3 quote sample paths now use a generic latest-value UI mailbox with a 250ms ticker, one pending UI callback, and terminal zero delivery. Every wire sample is observed before coalescing. The trailing value is flushed even if the socket becomes quiet; terminal clear replaces an already queued sample. The ticker is joined on session exit. No added network requests or changes to provider budgets. Shared overlay admission permits only regular 1m ordinary/hollow candles with a live attached feed, healthy history, and no replay/picking. Shared sample geometry checks finite positive prices, extrema, aligned adjacent labels and finite plot coordinates; same-minute range is offset from the historical body. Provider-specific reference, source, revision, adjustment and freshness checks remain separate. Provisional OHLCV uses the same common gate but still wins over sample drawing only when its distinct candle is eligible. Replay gap-fill tests verify live() sees the full sequence and never overwrites existing labels beyond the visible replay cut. Legacy Binance/V2 bar streaming remains unchanged; this is not a unified durable candle feed.

## Incremental raw window rollover (opt-in)

OPENBAR_V3_INCREMENTAL_RAW_ROLL=1 enables a client-only experiment for ordinary raw minute chart windows. At rollover load just [old.End,new.End) with the existing pinned snapshot endpoint. Replay up to four HTTP revision pages against the retained overlap, stopping at the tail snapshot's exact event ID (even if the response includes newer commits); retain newer suffix for the next regular poll. If the old cursor already skipped right-hand events, the independently pinned tail supplies those rows. Drop expired left rows, then merge disjoint ranges at one cursor. Same DB epoch, monotone revision, receipt, finality, and existing overlap validation remain mandatory. Invalid/expired/unreachable cursor, budget excess, malformed page or canceled context fail closed with no prior mutation and no silent full reload; reopen chart for recovery. The full-window default is unchanged. This reduces transferred rows when the revision backlog is small; it can increase requests by one or more revision pages, and SQLite/latency savings are not yet benchmarked. No new Hub endpoint, schema, provider call or coverage claim. Tests include preconsumed tail events, a revision inside overlap, a page extending beyond target, old epoch, missing target, revision jump and row cap. Real Hub wire parity and benchmark are follow-up gates before changing the default.

## Raw rollover parity gate

The cross-repository workflow now generates a 1024-row synthetic SQLite/HTTP transcript at the pinned Hub SHA, then replays the exact authenticated request paths and response bytes through the real OpenBar Client. Assert full Checkpoint deep equality at the same pin (including exact decimals, confirmed correction, original receipts and revisions), recovered preconsumed outside event, and later suffix revision still available. Compare actual HTTP request count and JSON payload bytes (sparse fixture expects 4 full requests vs 2 incremental). Log measured Hub handler elapsed time and OpenBar local transcript replay time separately; these are single fixture observations, not production throughput or isolated database timings. The incremental mode remains opt-in until multi-page revision burst, retention-expiry and real desktop/load checks are complete.

## Raw rollover CPU and retention follow-up

Sparse 1024-row CI fixture previously measured 209044 vs 1890 response bytes (4 vs 2 HTTP requests), but incremental client replay was slower in the single-run sample. Keep one private index across revision pages, validate incoming events and row transitions once, clone/sort only at the final publication, and reuse the already validated overlap check. Ordinary Poll retains its public validation. Also enforce monotone CommitID across rolling pages. Tests exercise 257/1024 successful revisions, 1025 budget failure, mid-drain 409, cross-page commit regression and immutable prior. The real SQLite transcript now prunes events and checks explicit full recovery after actual HTTP 409. No silent resnapshot or default switch; new performance logs must be checked before drawing speed conclusions.

## Bounded raw rollover recovery

When incremental raw rolling is explicitly enabled, a real revision HTTP 409 or exhaustion of the four revision pages after a validated tail pin carries a typed recovery permit bound to dataset, prior cursor, old/new range and minimum tail cursor. The chart loader may spend at most two full local recovery attempts per session, separated by five minutes, under the same poll deadline. Generic resync/limit, tail errors, missing target, revision conflict, malformed response, row cap, cancellation or foreign epoch never qualify. Recovery rechecks full overlap and rejects a cursor behind the observed tail even if newer than prior. On success publish normally with a local recovery source label; on failure retain no partial replacement and use existing quarantine path. The cross-repository real retention transcript now exercises the bound recovery method. Default remains full-window until later acceptance.

## Default raw rollover and recovery integrity

Development branch default now selects incremental raw minute rollover when OPENBAR_V3_INCREMENTAL_RAW_ROLL is unset or 1; set 0 for the previous full-window implementation. Invalid settings fail before a raw chart cache request. Native and forward-adjusted routes are unchanged. Recovery retains immutable evidence of the tail and all successfully applied partial overlap revisions; a full snapshot must preserve both in addition to the original checkpoint. At the exact tail pin its right-hand rows must be identical, including absence. Existing two-attempt/five-minute budget remains. Default promotion follows 14/14 CI on the previous bounded recovery baseline, including actual SQLite retention. This change itself still requires CI and real desktop/load acceptance; it is not a production release.

## Shared live session leases and optional renewal

Yahoo native quote, V3 provider quote SSE, and provisional SSE share the same lease implementation but keep independent transport budgets. Attempted dials consume budget, at most one active lease per transport; stale release cannot free a newer lease. Default lifetime caps remain four starts per process, V3 quote at most two sessions/watch with one-minute spacing, Yahoo and provisional one session/watch. `OPENBAR_ALLOW_LIVE_RENEWAL=1` is a separate explicit authorization to replace the lifetime cap for Yahoo and V3 provider quote with at most 12 starts in a rolling hour per transport and 32 sessions per watch, with one-minute minimum start spacing and one-minute pause after renewable end. Existing provider opt-ins remain required; neither the provider quota nor cross-process allowance is implied. Hourly exhaustion stops the watch, not an unbounded retry. Only normal EOF/close or local deadline after valid samples qualifies; malformed wire, HTTP/auth failure, unexpected transport failure, empty session and cancellation stop. Each connection resets the quote accumulator; a single watch-context mailbox coalesces zero/revocation and subsequent samples without old per-connection queued writes. No automatic source fallback. Provisional SSE retains its existing nonrenewing budget because production stream ownership and epoch handoff are not yet mounted. These bounded sessions are a development bridge, not unlimited streaming, and require real provider/desktop acceptance before expanding the default.
