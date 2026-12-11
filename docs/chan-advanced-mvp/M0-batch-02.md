# M0 batch 2 — verified smoke, source inventory and baseline sampler

Parent 81ab9d706d530627c8e095b5b83f035df1f8e69f. Frozen ZIP and TASKS/DESIGN/COMPATIBILITY/REFERENCE_PARITY/ACCEPTANCE/BENCHMARK re-read. Stage remains M0, no Go production change, no M1.

Actual parent CI https://github.com/One-Piecs/OpenBar/actions/runs/48718455788: Linux core/race, Windows unit/UI, cross-build success. Linux log: "Verified 45 explicit keys; 6 variants; 96 prefixes each"; all six differentPrefixes arrays empty (576 paired synthetic prefixes). Legacy 20/20, direction differences 0/20, four threshold witnesses contained in baseline; 0 captured. Artifact https://github.com/One-Piecs/OpenBar/actions/runs/48718455788/artifacts/16489780274; GitHub digest sha256:1fb62cb9b41b17c76e5e34619c6845018223700656fd10dd7f478a3b0cf85630, not locally rehashed. M0-04 profile/synthetic smoke verified at parent. G0 remains blocked on captured evidence.

Batch changes:
- M0-02: tracked Go source lexical inventory records all candidate line hits, file hashes and direct consumers in CI log; not semantic exhaustive proof. Audit actual field consumers in indicator.go, chan_state.go, chan_runtime.go, chan_overlay.go, chan_history_view.go, chan_detail_view.go, chan_forecast_snapshot.go, chan_plan_store.go; legacy Chart/Zone/Leg field layout unchanged. Indicator generic paramChoice clamps invalid values to last option (would accidentally enable advanced for large invalid values); M0-06 must explicitly reject invalid CHAN engine values before generic normalization. No global param behavior change. M0-02 remains pending until inventory review.
- M0-04: optional pinned SHA256 JSON input for one continuous 1m/5m/15m/1h block, explicit source/session/adjustment/provenance/closedOnly; no gap repair or inference. Prefix count capped 400 to bound offline quadratic smoke. No captured admission claim. Real upstream per-pen full_area/peak/slope plus independent endpoint-bounded metrics and first exact reference-record observations; no inferred ConfirmedAt, no matched-domain fixture claim. Python source Bi/Bi.py actual metric floor/peak scope/slope verified. Independent full_area uses sum(abs(histogram)) on raw inclusive endpoints; warmup separately marked. All changes require actual CI check.
- BENCHMARK M0: standalone sampler calls pinned actual Analyze + Assess on three reproducible synthetic 2400-bar datasets and old/new; 3 x 100 warmup + 1000 measurements per combination, 18 sessions, raw 18000 ns values, deterministic result hash outside timing, input hashes, environment, nearest-rank P95. No G9 target claim; shared runner not native machine. Dedicated clean detached baseline, no release change. Fixture quality (pen/segment/zone counts) must be reviewed before freezing M4 dataset; no premature performance pass.
- M0-07: all in one existing Linux job and existing artifact; no additional workflow, preview, release or external runtime dependency. Original tests preserved. No source changes under work.
- M0-05/06 depend on completed consumer audit/profile per TASKS. Not yet implemented; no hidden or visible Advanced toggle. No captured fixture or G0 waiver. Do not progress to M1.

Reproduce (from branch root, verified pinned reference checkout):
```sh
python3 tools/chanpy_reference.py .chan-python-reference /tmp/chan-m0-smoke
python3 tools/chanpy_reference.py .chan-python-reference /tmp/chan-m0-custom --input /path/to/fixture.json --input-sha256 <verified-file-sha256>
python3 tools/chan_m0_source_inventory.py /tmp/source-inventory.json
# in pinned d88d749 clean work module
go run /absolute/path/to/branch/tools/chan_legacy_baseline.go /tmp/legacy-raw-baseline.json
```
Input JSON schema: schemaVersion=1, kind=synthetic or captured, symbol, interval, session, source, adjustment, provenance (strings), closedOnly=true, bars (t,availableAt,o,h,l,c,v); contiguous one block, timestamps seconds-aligned Unix ms; explicit close label equals period end. No real data submitted to Git. External fixtures must be independently admitted and not treated as real merely because kind=captured. Legacy captured G0 still uses existing trend-workbench generator's input format.

This is a partial M0 commit, all newly added steps PENDING until CI log and output reviewed. No fake PASS. Local network blocked and local Go version below pinned requirement; no local full repository execution.
