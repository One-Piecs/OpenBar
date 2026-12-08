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
