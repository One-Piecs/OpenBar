# V2/V3 functional parity audit (development baseline)

Scope: OpenBar 1d6356c558b51dc4a06e22d7718d9001b7687471 and
Hub ebbd1f89b9ce9360b59e12730cd814dc45bafc59. This is a code/contract
audit, not a live desktop or market acceptance report.

| Surface | V2 legacy | V3 default route | Assessment |
|---|---|---|---|
| Stock routing | US and Eastmoney with fallback | US/HK and selected SH/SZ stock cache datasets | Partial: unsupported indices/funds remain explicit errors |
| Intraday intervals | Native and custom grouping | 1/2/3/5/10/15/30m, 1h complete observed buckets | Partial |
| Calendar intervals | Native and multi-period grouping | Native 1d/1w/1M; trusted long-period bounds and uniform factor | Partial: no multi-day/week/month synthesis |
| History | Provider acquisition and backward paging | Pinned cache, local chart paging up to 10000 rows, minute 31 days, native 730 days | Partial |
| Adjustment | Legacy Hub/provider and fallback conventions | Exact owner-registered factor record and forward projection | Different basis; no numerical equivalence assertion |
| Raw acquisition | Legacy provider-backed routes | Opt-in bounded regular 1m/1d explicit and startup sync | Partial; no automatic long-period/ETH collection |
| Extended sessions | Legacy extended-session data/quotes | Separate US all-session minute cache and factor | Partial; coverage unknown |
| Continuous bars | Legacy stream/gap recovery | Bounded cache revision drains, optional factor rollover | Not equivalent; no direct provider bar subscription |
| Watchlist quotes | Legacy feed watch and provider/fallback quotes | Opt-in budgeted display-only pull or active-symbol SSE | Partial; freshness and quality checks; no execution feed |
| Metadata | Legacy Symbols and provider lookup | V3 adapter Symbols explicitly unavailable; existing separate metadata paths not replaced | Not equivalent |
| Alerts and execution | Legacy live feed consumers | Cache projection and provider display quote isolated from live/trading consumers | Intentionally not equivalent |
| Research | Legacy ordinary analysis | Separate pinned minute research workspace and causal storage | Different contract |
| Failure behavior | Provider fallback in Longbridge.Klines | Explicit failure, no automatic V2 fallback | Intentional |
| Deployment | Embedded V2 or configured Hub | Separate loopback V3 service, raw cache and trusted factors | Requires owner preflight |

Code references: work/market/longbridge.go, work/market/interval.go,
work/v3_chart_feed.go, work/v3_chart_aggregate.go,
work/v3_chart_history.go, work/v3_chart_auto_sync.go,
work/v3_chart_factor_roll.go, work/v3_quote_display.go,
work/v3_quote_sse.go, work/settings.go and docs/V3_DEFAULT_ROUTE.md.

## Acceptance boundary

The ordinary V3 route can be tested offline against the paired Hub's actual
wire transcripts. A successful candidate matrix proves those synthetic
contracts, not real entitlement, market calendar completeness, adjustment
authority, indefinite streaming, desktop runtime or execution safety.
Keep HubV2 explicit rollback available. Do not silently populate missing
cache rows, infer factor values, or route unsupported requests to a different
provider. Native macOS validation belongs to formal release only.

Priority before broad production equivalence: obtain independently trusted
factor evidence and actual authorized data; perform paired local deployment
and desktop preflight; establish a bounded, explicitly authorized live bar
acquisition lifecycle and prove its correction/finality semantics. Custom
periods, unsupported instruments, metadata and quote parity remain
separate decisions. Do not change the default route or release based on
this document alone.

## Production correction — release blocker

V2 is the ordinary desktop default until every applicable V2 market-data
capability passes parity on V3. Missing HubV2 settings (including old files
that omitted false) select V2; explicit false is persisted for V3 testing.
Keep existing credentials, user ETH intent and local cache files untouched.
V2 embedded mode is used when enabled and no external configuration overrides it.

Required release evidence (all pending until demonstrated):

- [ ] V2 versus V3 instrument, interval, historical paging and adjustment
  capability inventory, including unsupported instruments and metadata.
- [ ] Real provider WS lifecycle: subscribe, unsubscribe, switch symbol,
  reconnect, resubscribe, backfill missing intervals, merge corrections.
- [ ] Live in-progress candles with event-time ordering, duplicate rejection,
  volume semantics, session boundaries and finality; no synthetic fill.
- [ ] RTH/ETH and supported overnight sessions independently verified with
  entitled provider data; unavailable sessions explicitly labelled.
- [ ] Watchlist, chart, header and detail use consistent source/session/as-of
  semantics; candle close is not misrepresented as an execution quote.
- [ ] Automatic source fallback on errors or stale data with whole-series
  replacement when bases differ; recover without corrupting or mixing series.
- [ ] Cache is optional acceleration; empty, stale and offline states cannot
  masquerade as live connectivity. Auth renewal preserves authorized data.
- [ ] V2 live consumers (alerts, indicators, strategies and existing execution
  paths) retain their behavior without bypassing authorization/safety gates.
- [ ] Real desktop acceptance with authorized data and market-session evidence;
  CI, synthetic transcripts and package smoke tests alone are insufficient.
  macOS validation remains mandatory for formal release.

Do not promote V3 or change the production default until the above evidence
is recorded. This document is a release policy, not an automated release gate
or a claim that parity has been implemented.
