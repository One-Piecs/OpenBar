# Quote / candle dual-channel capture and replay

This diagnostic is opt-in, captures actual existing OpenBar subscriptions, and
does not alter market routing, OHLCV rules, or create extra subscriptions.
It records normalized incoming quote/candle/price-preview fields, local receipt
time, a process-local connection number and wire sequence, accepted quote,
forming callback, preview callback, and the exact inputs/outputs of the vendor
visual projection. It never records headers, tokens, account IDs or URLs.
Capture is bounded (100,000 records, queue of 2,048). Nonzero Dropped means
the result may be incomplete. Use a new filename for each capture.

## macOS

Quit all existing OpenBar processes first. Unzip the diagnostic candidate,
then run the actual binary from Terminal (adjust the app path if necessary):

```sh
OPENBAR_MARKET_TRACE_FILE="$HOME/Desktop/soxl-$(date +%Y%m%d-%H%M%S).jsonl" \
OPENBAR_MARKET_TRACE_SYMBOL="US:SOXL" \
OPENBAR_MARKET_TRACE_PERIOD="1m" \
/Applications/OpenBar.app/Contents/MacOS/OpenBar
```

Keep the existing Hub unchanged, open SOXL 1m ETH and reproduce the lag.
Capture about 60–120 seconds; quit normally. Share the JSONL file only if
comfortable disclosing this symbol, timestamps and market prices. No token or
account credentials are required. No capture runs by default.

## Windows (PowerShell)

```powershell
$env:OPENBAR_MARKET_TRACE_FILE = "$HOME\Desktop\soxl-$((Get-Date).ToString('yyyyMMdd-HHmmss')).jsonl"
$env:OPENBAR_MARKET_TRACE_SYMBOL = "US:SOXL"
$env:OPENBAR_MARKET_TRACE_PERIOD = "1m"
& "C:\path\to\OpenBar.exe"
```

## Replay

From a matching diagnostic source checkout, run in work/:

```sh
OPENBAR_MARKET_REPLAY=/absolute/path/to/soxl.jsonl go test -run '^TestMarketCapturedProjectionReplay$' -v .
go test -run '^TestMarketDualChannelSyntheticReplay$' -v .
```

The replay invokes production projection functions using each captured
projection's canonical tail, immutable frame chain, dedicated preview,
closed-through boundary, verified request cut and clock. It compares the
visible tail and provisional flag with the recorded result, and counts quote
changes with an unchanged visual tail. This is projection replay, not a
complete UI/WebSocket simulator. Raw ingress records allow separate analysis
of missing or rejected events. Equal-second exchange events and local
millisecond receipt cuts are not the same ordering domain; the synthetic test
documents one possible existing failure mechanism, not proof of the actual
SOXL incident. No actual authenticated trace was available in CI.


## Candidate comparison

The initial real capture contained 16,477 projection records, 522 quote pushes,
508 candle pushes, and no dedicated preview frames. The client cannot know
why the Hub emitted none from this trace alone (the original trace did not
record the negotiated feature). The next trace records whether the preview
capability was advertised. A reduced synthetic regression reproduces the
observed independent REST/stream low-price mismatch; newer forming frames
can update the display without narrowing official extrema or inventing
volume. Old or unverified range conflicts still fail closed. Separate
receive time permits a later dedicated price preview from the same socket
to update a forming row even within the same exchange second. The existing
conservative REST event-time guard remains.

Run the candidate against a prior trace (intentional changes are reported,
not mistaken for replay errors):

```sh
OPENBAR_MARKET_REPLAY=/absolute/path/to/soxl.jsonl OPENBAR_MARKET_REPLAY_COMPARE=1 go test -run '^TestMarketCapturedProjectionReplay$' -v .
```

The raw capture is not stored in the repository. A Hub-side same-second
preview candidate must be tested separately with a new capture; the client
does not assume it explains all absent previews. No Hub dependency upgrade
or production deployment is included in this client patch.


## Joint candidate

A second same-symbol trace with unified sessions enabled established that the
preview was being produced and delivered. The remaining client-side open
conflicts now contribute only a provisional close when the same-bucket frame
is newer than the verified cut. The official open/volume are retained and
the official range is not narrowed. A genuine flat zero-volume carry-forward
seed retains the existing placeholder replacement behavior. Closed bars,
session mismatches, and old conflicting frames remain protected.

Test this candidate with the external Hub diagnostic candidate on the same
host/configuration, explicitly setting LB_HUB_UNIFIED_US_SESSIONS=true.
The embedded Hub dependency stays pinned to the frozen version in this
candidate; use the external diagnostic Hub for a paired validation.

Conflicting open frames must also have positive observed volume. Preserve
the previous test that a zero-volume frame cannot advance a carry-forward
placeholder. For comparison of legacy captures, the replay reconstructs
preview receipt time only from a preceding matching preview_received
record. Strict replay still rejects malformed JSON and dropped records;
a truncated capture must be repaired into a separate analysis copy before
replay, and any excluded tail documented.


## Reliable ordering and quote fallback guard
The fourth capture showed 138 previews sharing a receipt millisecond with
the preceding forming frame. Carry a process-local connection identity and
the validated reliable-v1 sequence through the display-only adapter.
An accepted later sequence can advance a preview within the same
millisecond, but cannot bypass the official event-time cut, bucket, session
or closed-row checks. Sequences from different connections cannot be
compared. Legacy unsequenced clients retain the prior receipt guard.

A watch batch can also fall back while the candle subscription stays active.
Recent, valid US overnight quotes are protected against untimed or
other-session fallback observations at both the UI mailbox and merge.
The two-minute freshness limit is retained; this is not an indefinite
freeze or a claim that an untimed fallback becomes accurate after expiry.
Explicit HubOff bypasses the UI guard. Other markets retain their previous
behavior. Trace records distinguish watch fallback and rejected quote.
No change to formal OHLCV, Hub aggregation, request cadence or embedded
dependency is included.


## Fifth capture: carry-forward placeholder across REST cut

The fifth paired capture contains a valid same-bucket positive-volume
forming observation followed by a flat zero-volume REST row. The request
cut is not a vendor trade watermark. Preserve that reliable observation
for provisional display when the official row is a valid flat zero-volume
placeholder and the cut is in the current bucket. The existing strict cut
remains for unsequenced frames and non-placeholder conflicts. The new rule
does not synthesize a trade, override canonical history, change the price
preview gate, or change the sealed-row policy.

Offline projection comparison on the fifth uploaded capture (not committed):
46,666 projections, zero baseline reproduction differences, 698 changed
placeholder projections from five frame/cut pairs. Valid overnight price
mismatches 9,546 -> 8,946; longest continuous mismatch 5,093 -> 3,890 ms;
quote changes with unchanged visual close remain 50. These are offline
candidate results, not a new live test. No new Hub build is needed.


## Sixth capture: same-second REST cut and independent watch recovery

The paired recovery capture contained 31,623 valid overnight projections.
A conservative offline port of the current projection produced zero
baseline differences. Restricting the REST exception to a whole-second
event in the same second as the cut, later receipt, positive trade activity,
same bucket and strictly later reliable sequence on the same connection
changed 969 projections: 733 previously unequal quote comparisons became
equal, and 110 previously equal comparisons became unequal. Net mismatches
10,469 -> 9,846, longest 6,975 -> 6,181 ms, quote-change/unchanged-close
58 -> 51. These are counterfactual projection results, not a live test
or proof that the independent quote is authoritative. Earlier seconds,
legacy messages, closed rows and missing buckets remain blocked.

The capture also showed a failed watch socket followed by six rejected
fallback quotes and a new subscription approximately 31 seconds later.
Allow one early retry after a ready socket fails while its endpoint remains
current. The retry waits one second and is limited to one per 30 seconds
per batch; application errors, initial connection failures and repeated
failures retain the existing fallback/capacity policy. Synthetic socket
test covers a successful retry; actual recovery duration is unmeasured.

Keep preview clearing on subsequent candle frames unchanged: the trace
does not establish an exchange trade watermark sufficient to distinguish
a delayed aggregate from a newer actual trade. No Hub change or request
cadence change in this patch. No raw traces are committed.
