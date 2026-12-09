# V2 production market feed contract — P1 source audit

Baseline: OpenBar 242ca39384e198efe66a31826a857e7963df0c0c, V2 selected
on the same V3 development tree. Earlier 26a9fcc7 is historical context
only; it predates later ETH/overnight and reliable-stream fixes.
This is a source audit, not a claim of live entitlement or functional parity.

## Existing interfaces and behavior

| ID | V2 source and behavior | Required V3 production acceptance |
|---|---|---|
| M01 | work/market/market.go Feed: Klines, Stream, Symbols, Watch | Preserve cancellation, errors, paging, callbacks and metadata; separate strict research interface |
| M02 | work/app.go feedOf/barFeed (1465–1524): US Longbridge/Yahoo, Eastmoney Longbridge/Eastmoney; crypto and other routes unchanged; StocksETH selects all vs intraday | Preserve routing, per-chart session intent and explicit Hub disable |
| M03 | work/market/longbridge.go hubKlinesDepth/Klines (448–610): forward-adjusted provider history, native and grouped intervals, exchange-local offset paging; fallback on provider failure | Provider-backed history without pre-populated cache; equivalent supported periods and paging; identify adjustment basis |
| M04 | work/market/longbridge.go hubPeriods (419): 1/2/3/5/10/15/20/30/45m, 1/2/3/4h, 1d/1w/1M; other supported periods grouped | Exercise each native interval and representative custom calendar/intraday periods; preserve exchange boundaries |
| M05 | work/market/longbridge.go stream/streamOnce (871+), hubStream (1283+): WS candlestick snapshots/push, session selector, custom period 5s history poll | Native authorized stream for supported periods; explicit transport type; don't require WS for derived periods if equivalent updates are available |
| M06 | hubStream (1283–1518): US 1m provisional/confirmed distinctions, post-close reconciliation scheduled at open+65s, bounded retries, rejection of already-corrected rows | Preserve provisional updates and authoritative corrections; late provisional cannot overwrite final; no invented finality |
| M07 | hubStream (1371+), runUSOvernightBridge: all-session US intraday bridge, filters maintenance/weekend flat zero-volume bars | Session-aware bridge where provider native push is insufficient; no fake closed-session candles; entitlement-dependent overnight coverage |
| M08 | StreamWithSource (1525+): 30s backup stream window, then primary retry; reliable mode returns error instead | Distinguish transport and source; automatic ordinary fallback/recovery; strict research fails closed; incompatible source series must not merge |
| M09 | Watch/watchOne (1547+), Quotes (786+), Extended (683+): per-symbol isolation, quote fallback and extended quote handling | Multi-symbol quotes, isolated failure, source/session/event time, previous-close semantics; no daily snapshot mislabeled as overnight |
| M10 | work/app.go feedOrdinary (681+): provider history seed, shared live updates, reconnect backoff 1–30s, overlapping refetch; reset if gap exceeds page | Preserve live callbacks, correct merge and no permanent gap after reconnect |
| M11 | work/feed_gap.go recoverFeedGap/recoverFeedBootstrap: bounded range repair, recent initial-page inspection, generation and feed epoch guard, only still-missing labels | Repair while stream runs; late repair cannot overwrite live updates; respect calendar and session boundaries |
| M12 | work/app.go loadOlder/olderCame (978+): backward history paging | Real provider paging, not merely revealing rows of a fixed checkpoint |
| M13 | work/cell.go feedKey/joinFeed/leaveFeed (216+): shared feed ownership | Deduplicate matching subscriptions; release only when last consumer leaves; avoid cross-session aliasing |
| M14 | work/app.go follow (1123+), feedOrdinary: coalesced quote delivery, chart/quote integration, alert and indicator paths | Maintain responsiveness and V2 live consumer behavior without bypassing execution safety |
| M15 | work/market/yahoo.go Stream (614+), Watch (940+): provider-specific polling routes | Preserve the implemented fallback behavior; provider WS availability does not imply OpenBar uses WS for every route |

## First engineering increment (P2)

- Inventory the pinned Hub native module's actual subscription capabilities;
  add a production-only contract for provider event delivery independent of
  checkpoint/factor registration. Keep research revision protocol intact.
- Reuse existing market.Feed and shared feed lifecycle; map source, session,
  event/receipt time and candle finality explicitly rather than inferring them.
- Prefer authoritative provider candle subscription when supported. Only build
  from trades where trade completeness, volume semantics and recovery are
  established. Quotes alone are not a source of authoritative OHLCV.
- Bootstrap with provider history and reconcile subscription overlap; guard
  cancellation and late callbacks. Build deterministic tests for each M-ID
  before calling the feature equivalent.
- Preserve per-symbol entitlement errors and fallback; use whole-series
  replacement when provider or adjustment basis changes.
- Record actual test names and live acceptance evidence for each M-ID in the
  functional parity checklist. An unchecked or unsupported capability remains
  a production release blocker.

## Known V3 gap at this baseline

work/v3_native_desktop_chart.go has provider candle Klines and a Stream method
which polls every 15s (not native candle WS). work/v3_native_minute.go admits
regular 1m data for its raw minute sync. The existing ETH fallback is a
mitigation, not native extended-session support. Neither cache revisions nor
quote display events prove real-time OHLCV parity.

## Limits

This source audit does not establish provider entitlements, exact latency,
calendar accuracy, correctness of every V2 implementation or all supported
custom intervals. V2 heuristics (including calendar/gap detection) are not
proof of completeness. Do not copy known defects just to pass parity.
Real authorized market-session acceptance is required, and V2 remains the
default pending release acceptance.
