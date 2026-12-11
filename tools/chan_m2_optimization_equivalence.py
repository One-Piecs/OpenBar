#!/usr/bin/env python3
"""Verify fixed historical outputs; 48 full-core baseline uses explicit old cap.

Actual production fingerprints and coverage restoration are separately
asserted by the Go full-core and independent exhaustive high-load gates.
"""
import hashlib
import json
import pathlib
import sys

BASELINE_COMMIT = "0354b7b560a8943f70fe579a24337f94464d399d"
BASELINE_ARTIFACT = "16499612548"
# Full-coverage production baseline, independently verified from actual
# artifact 16502004823 (be9d83b). Both historical and current gates remain.
FULL_COVERAGE_COMMIT = "be9d83b7ad4370f74f61a1debae5a982ed71a234"
FULL_COVERAGE_ARTIFACT = "16502004823"
# Independently verified against 407d355 artifact 16498541924 as well.
EXPECTED = {
    "m2-bsp-prefix-evidence.json": "abe49c21c69822527cf1a4bd21d2848b1d75abc41863b0f9b827f86f316dbe9f",
    "m1-raw-native-prefixes.json": "18e8ebb3f4d3070807406cf665996827f9342b7a8f7dbf878db21b9f1771b620",
    "m1-first-visible.json": "32a91bc23fc27d462fde19c12348cc8723197c3e1af3447afc17454c5dc3a826",
    "m2-bsp-raw-reference.json": "9fd09d9b4fd2e5288543cb0c4417d63394c22f4b25d7dfa8b5b3f16d312f6629",
    "48_input_config_result_manifest": "481ba96de08619a85cfe94b488c796e60d3668153b1ea6e1d980e6d6f0136f20",
    "48_full_coverage_production_manifest": "fcd0c7292009ed44e393c8b6083dad61e7008c37aaa5ad441bce6f6646b22188",
    "m2-high-load-proof-audit.json": "5eb5d091b86102082840176bfa672f8661102371459521efb779bd3e79a3234e",
}
def sha(data):
    return hashlib.sha256(data).hexdigest()

def main():
    root = pathlib.Path(sys.argv[1])
    actual = {}
    errors = []
    # All seven gates are required. Run after the high-load audit.
    expected = dict(EXPECTED)
    for key in expected:
        if key.endswith(".json"):
            p = root / key
            if p.is_file():
                actual[key] = sha(p.read_bytes())
            else:
                errors.append("missing " + key)
    try:
        rows = json.loads((root / "m2-preliminary-full-core.json").read_bytes())["results"]
        if len(rows) != 48:
            raise ValueError("expected 48 combinations")
        keys = ("Dataset", "Config", "InputSHA256", "ResultSHA256")
        records = [{k: row[k] for k in keys} for row in rows]
        actual["48_full_coverage_production_manifest"] = sha(json.dumps(records, sort_keys=True, separators=(",", ":")).encode())
        # Keep historical SHA pin intact, not regenerated from new output.
        # The old cap must reproduce every original full result exactly.
        for record, row in zip(records, rows, strict=True):
            record["ResultSHA256"] = row["CappedResultSHA256"]
        if any(row["Diagnostic"] == "historical_probe_budget" for row in rows):
            raise ValueError("production still limited")
        actual["48_input_config_result_manifest"] = sha(json.dumps(records, sort_keys=True, separators=(",", ":")).encode())
    except (OSError, ValueError, KeyError, TypeError) as e:
        errors.append(str(e))
    for key, want in expected.items():
        if actual.get(key) != want:
            errors.append("mismatch " + key)
        print(key, "PASS" if actual.get(key) == want else "FAIL", actual.get(key), flush=True)
    payload = dict(baselineCommit=BASELINE_COMMIT, baselineArtifact=BASELINE_ARTIFACT,
                   fullCoverageCommit=FULL_COVERAGE_COMMIT, fullCoverageArtifact=FULL_COVERAGE_ARTIFACT,
                   expected=expected, actual=actual, errors=errors, pass_=not errors,
                   fullCoreComparison="explicit eight-probe baseline; actual production coverage verified separately")
    (root / "m2-optimization-equivalence.json").write_text(json.dumps(payload, indent=2, sort_keys=True)+"\n")
    if errors:
        raise SystemExit("; ".join(errors))

if __name__ == "__main__":
    main()
