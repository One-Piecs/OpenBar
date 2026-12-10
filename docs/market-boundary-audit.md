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


## Final offline checks (CI #288)

The candidate c826a7828a37703bbc1e6e707e96fbb578d66037 passed Linux,
Windows and cross-compilation (including the market race and correctness
gates). The Linux microbenchmark on 3,000 canonical rows reported:

| Session | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| Intraday | 151585 | 221272 | 2 |
| Pre | 91596 | 221240 | 2 |
| Post | 62787 | 221235 | 2 |
| Overnight | 89250 | 221240 | 2 |

These are candidate-only measurements; they are not a baseline comparison
or a guarantee of screen-present latency. Hub Recovery Contract #16 passed.

Run the paired application-level benchmark from a clean repository checkout:

```sh
git fetch --no-tags origin 2cdd0df2b116fb69f1e548beb86ee81299ec6988
python3 tools/market_boundary_benchmark.py --candidate HEAD
```

It uses the same 3,000-row fixture and three repeated measurements for each
session on both commits, in detached temporary worktrees. It checks
functional results and reports median CPU time, bytes and allocations.
Timing differences are evidence to investigate rather than an arbitrary
flaky CI threshold. The result is still not an end-to-end measurement.

## Live acceptance (not yet executed)

Use the same Hub instance/version, market-data entitlement, symbol, session,
period, adjustment and closed time window on the frozen release and the
candidate. Never send access tokens or account credentials in logs. For
a US equity with sufficient coverage, the existing local-only tool checks
the vendor HTTP diagnostic against the Hub fresh WS-backed REST snapshot:

```sh
# Set HUB_TOKEN locally via your normal secret-management mechanism if required.
# Replace the URL with the actual local Hub origin; do not use a remote URL.
python3 tools/longbridge_parity.py --hub-url http://127.0.0.1:PORT --symbol AAPL.US --period 1m --session intraday --adjust none --count 200 --recent 30
python3 tools/longbridge_parity.py --hub-url http://127.0.0.1:PORT --symbol AAPL.US --period 1m --session all --adjust none --count 200 --recent 30
```

Exit 0 means matched captured closed rows; 1 means a difference; 2 is
inconclusive. Run during the relevant sessions (RTH, Pre, Post, Overnight);
a matched all-session tail is not proof that every session was observed.
Both-side omissions are outside the transport comparator's scope. For
HK/A-share adjusted histories, capture matching vendor and chart rows with
the actual basis rather than assuming the US diagnostic proves parity.

| Acceptance case | Required observation |
| --- | --- |
| Same-source history | Identical timestamp/session and OHLCV on matched closed rows; investigate every missing row |
| Active forming candle | Price axis, candle Close and chart receipt-to-painter metric advance together; no new sustained delay versus baseline |
| Background/resume, quiet push | Repaint and authoritative calibration recover without a synthetic bar |
| Disconnect/reconnect | Overlap verified before merge; no duplicate historical alerts |
| Endpoint/tier switch | Old frames rejected, replacement seed applied, Wave cache not mixed |
| Failure/fallback | Existing fallback behavior maintained; pending data never unlocks strategies |
| HK/A shares and adjustments | Same source, session and corporate-action basis; compare separately from US |
| Final release gate | Record actual capture windows and baseline/candidate observations; complete CI |

Use the existing chart source tooltip and receipt-to-painter diagnostic.
This measures software rendering submission, not physical screen
presentation. Compare the frozen and candidate builds on the same machine
under comparable chart layouts, symbol count and market activity.


## Candidate packages

CI #289 passed Windows and cross-compilation, but the paired benchmark
failed before executing the baseline because its fixture translator omitted
a standalone Bar type qualification. The generator now handles that
literal and has Python tests for both versions and sample collection.
This was a validation-tool error, not a production-code test failure.

The branch-only Market Boundary Preview job builds unsigned Windows x64 and
macOS arm64 test packages on Ubuntu after all test and cross-compile jobs
succeed. Artifacts expire after 14 days. They are not release or auto-update
assets, and the application version remains the frozen version. Back up
settings and test separately; no official release or Hub update is triggered.
