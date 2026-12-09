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
