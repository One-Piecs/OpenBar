# M1 batch 04 — verified first-visible evidence and raw difference audit

Tested parent 0221f73b2e918210042db14a487ae98c4c344342, CI 48731197506 SUCCESS (Linux core/race/market/Wave, Windows unit/UI/market/Wave, cross-compile). Preview jobs skipped as intended. Artifact 16493968776 actually downloaded and inspected, ZIP CRC PASS, SHA256 a28e8cd51f735ba869241cab826fb48e8d98fa34e08c0ca362f7a5179369fec8 matches GitHub metadata, all 22 manifest hashes verified. m1-core-tests.log PASS. No raw user market data in artifact or repo.

Actual 6,456 Go prefixes, no Known/first-visible assertion mismatch. normal seed/members/closed/directional exits = 6/4/6/6, over_seg = 22/52/18/14; four independent mirrored structure timelines passed. Six CZSList matched cases, normal and over_seg two positive zones each. Raw Python 10 cases, 2,068 step/fresh pairs, zero differences. Exact full-list matches (including provisional state): fractals 2068/2068, pens 280/2068, segments 404/2068, zones 1158/2068. These are prefix equality rates, NOT per-leg accuracy.

## Observed first-discrepancy review (actual artifact, 23 rows)

All first pen discrepancy endpoints and prices match exactly: reference Sure=true, native Sure=false. Fixed chan.py Bi/BiList.py update_bi_sure lines 86–103 and add_new_bi 143–147 mark new pen sure at creation; virtual-tail update lines 120–141. Fixed OpenBar Pens confirms only after next accepted pivot (structure.go). Allowed BASE_PEN_SEG / CONFIRM_TIME at these specific first rows, not a waiver for all later discrepancies.
All first segment discrepancies are reference provisional segment vs no Go segment. Fixed chan.py Seg/SegListComm.py collect_first_seg/collect_left_seg/collect_left_as_seg builds provisional tails; native Segments only uses confirmed contiguous pen run and requires three-pen start. Allowed BASE_PEN_SEG at those first rows.
All seven first zone discrepancies are reference Sure=false vs no Go zone. ALGORITHM_SPEC 2.2/2.3 requires confirmed seed owner, confirmed member run; reference virtual/unconfirmed zones not admitted as confirmed by MVP. Allowed CONFIRM_TIME / BASE_PEN_SEG for these first rows only. Exact reference fields preserved in original artifact; no change to calculation.

| fixture | first pen | first segment | first zone |
|---|---:|---:|---:|
| waves-normal |34|59|none|
| waves-over_seg |34|59|89|
| trend_dense-normal |26|41|91|
| trend_dense-over_seg |26|41|85|
| flat-normal |none|none|none|
| flat-over_seg |none|none|none|
| long_owner_up-normal |18|29|48|
| long_owner_up-over_seg |18|29|45|
| long_owner_down-normal |18|29|48|
| long_owner_down-over_seg |18|29|45|

## Remaining audit (this commit)

The prior diagnostic retained only first pair per category and exact full-list counts. That is inadequate to attribute later confirmed center differences: a reference provisional owner can coexist with a sure zone, and a different tail does not prove every earlier zone differs for a valid reason. Do not globally waive these. Keep prior exact counts; additionally count endpoint-only, tolerance with confirmation and confirmed-only lists, and zone comparisons stratified by full-base / confirmed-lists / different-base. Confirmed-only list equality is diagnostic, not proof of same continuous owner/run. Hard fail if full upstream lists equal but confirmed zone outputs differ. Export full Go raw-index pivots/pens/segments and zone identity/owner/seed/member/entry/exit/state/Known for every prefix in m1-raw-native-prefixes.json, paired by fixture/input SHA, actual two config hashes and observedPrefixAt with the existing Python raw evidence. This allows exact local dependency and ZONE_MEMBER review without another algorithm run. Existing matched test and causal gate unchanged. New audit is test-only; no production behavior change.

M1-01 through 04 implementation/initial tests PASS on parent; G2 center first-visible coverage PASS on tested inputs. M1-05 / G1 center raw discrepancy review PENDING until complete native audit and remaining differences classified, so M1 not frozen, M2 locked. Full G2 still requires BSP in M2; actual market admission and UI are M3. No release, tag, Hub changes, upstream merge or user capture required. New CI runs once, pending; no local full Go repo execution. Reproduce by running existing M1 CI step with CHAN_ADVANCED_RAW_AUDIT set.
