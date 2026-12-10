# Market boundary refactor: acceptance record

Baseline: OpenBar 2cdd0df2b116fb69f1e548beb86ee81299ec6988 (v0.17.0.202612100953).
Upstream: margbug01/OpenBar 892bbe062c1274bc5d735a041c7a58cdbb030ace.
Embedded Hub: 8a4159e3b3bf7ea896a23e3ef76b153d77a4f9b6 (unchanged).
Hub review branch: bf78420440afe7ec11baca6c7a7d73937c01f949, a merge of the actual embedded dependency and main documentation. All Go source and go.mod/go.sum blob hashes match the embedded commit.

## Boundaries

- Original Feed contract remains intact. Optional ChartFeed and RecoveringQuoteFeed capabilities isolate Longbridge behavior.
- Market package owns immutable forming projection, closed-row fence, integrity and push watermarks, missing-candle evidence and pinned history.
- The application retains chart/UI ownership, callback dispatch, Replay and alert reseeding. Moving UI state into a networking package is deliberately out of scope.
- Each chart generation owns its endpoint scope, recovery anchor, integrity and push watermark. A retired endpoint cannot be merged into a new seed. Replacement seed is a full series replacement, not a historical signal.
- Keep legacy ETH compatibility; the bridge body is identical to the baseline, isolated in longbridge_legacy_eth.go. Endpoint validation was added around the bridge, not to its aggregation algorithm.
- The forming projection body matches the baseline after normalizing package qualification and exported identifiers. Dependencies and default polling cadence are unchanged.

## Validation

OpenBar CI 281, 282, 284, 285 and 286 passed Linux/Windows and cross-compilation at their respective heads. The final generation-watermark changes require a new CI run. Offline tests check source transitions, stale response rejection, historical gaps, strict vendor candle ownership, provisional RTH/ETH rendering, and safety gates. A Linux microbenchmark now reports projection allocations and CPU time for 3,000 rows across RTH, Pre, Post and Overnight. This is not a screen-present or vendor latency measurement.

No authenticated live account was available during review. Do not claim real-world OHLCV parity, complete trade entitlement, or unchanged end-to-end repaint latency until measured. Existing tools/longbridge_parity.py compares closed candles from Hub WS/HTTP paths and official CLI captures; run on a real account with matched symbol, period, adjustment and session. Test active and quiet markets, background/resume, reconnect, endpoint rollover and late corrections. No change to Hub SDK version or publication is required by this refactor. Keep release gated by CI and real-market verification; never disable existing checks to obtain a green release.
