#!/usr/bin/env python3
"""M0 only: exhaustive tracked-file lexical inventory, not a semantic call graph."""
import collections
import hashlib
import json
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
PIN = "d88d74942de5704be2d5eee567616aea5dd2547e"
PATTERNS = {
    "legacy_fields": r"\.\s*(?:structure|bias|divergenceSignals)\b",
    "analysis_entry": r"\b(?:analyzeChan|assessChan|updateChanStructure|DivergenceSignals|CalibrateAppend|syncChanSeries|chanlun\s*\.\s*(?:Analyze|Assess))\b",
    "identity_and_stores": r"\b(?:chanForecastCacheKey|chanPlanStoreKey|chanForecastSnapshotKey|chanForecastSnapshotPath|chanPlansPath|chanCurrentJudgment|chanForecastJournal|chanMarketIdentity)\b",
    "input_and_replay": r"\b(?:chanClosedInput|chanVendorClosedPrefix|chanForecastAvailableAt|chanListedClose|chanLinkedCutoff|chanLinkedAt|chanLinkedContext|existingBarsSnapshot|chanListedHigherFeed)\b",
    "workspace_and_params": r"\b(?:chanIndicator|chanWorkspacePage|chanShowCallouts|tickChanMonitor|cloneIndicator|fixIndicators|chanPricePanel|watchChanDetail|chanSeriesState)\b",
    "legacy_literals": r"\b(?:chanChart|chanZone|chanLeg|chanlun\.(?:Chart|Zone|Leg)|Chart|Zone|Leg)\s*\{",
    "param_index_candidates": r"\b(?:Params|params)\s*\[\s*\d+\s*\]",
}
def git(*args):
    return subprocess.check_output(["git", "-C", str(ROOT), *args])
def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: chan_m0_source_inventory.py output.json")
    subprocess.run(["git","-C",str(ROOT),"merge-base","--is-ancestor",PIN,"HEAD"],check=True)
    changed = git("diff","--name-only",PIN,"HEAD","--","work").decode().splitlines()
    allowed = {"work/chanlun/config.go", "work/chanlun/advanced.go", "work/chanlun/config_test.go",
               "work/chan_advanced_params.go", "work/chan_advanced_params_test.go",
               "work/chan_draw.go", "work/indicator.go", "work/indicator_view.go", "work/chan_upgrade_test.go",
               "work/chan_divergence_draw_test.go", "work/chanlun/zone.go", "work/chanlun/zone_test.go",
               "work/chanlun/zone_reference_test.go", "work/chanlun/zone_causal_test.go",
               "work/chanlun/zone_raw_reference_test.go", "work/chanlun/momentum.go",
               "work/chanlun/momentum_test.go", "work/chanlun/momentum_reference_test.go",
               "work/chanlun/bsp.go", "work/chanlun/bsp_test.go",
               "work/chanlun/bsp_follow.go", "work/chanlun/bsp_follow_test.go",
               "work/chanlun/bsp_causal.go", "work/chanlun/bsp_causal_test.go", "work/chanlun/advanced_prelim_test.go", "work/chanlun/advanced_optimization_test.go", "work/chanlun/bsp_matched_reference_test.go", "work/chanlun/bsp_high_load_test.go", "work/chanlun/advanced_p95_test.go", "work/chan_state.go",
               "work/chan_advanced_state.go", "work/chan_advanced_state_test.go",
               "work/chan_advanced_input.go", "work/chan_advanced_input_test.go",
               "work/chan_runtime.go", "work/market/vendor_closed.go",
               "work/chan_advanced_linked.go", "work/chan_advanced_linked_test.go",
               "work/chan_overlay.go", "work/chan_advanced_draw_test.go", "work/lang/en.go",
               "work/chan_detail_view.go", "work/chan_advanced_workspace_view.go", "work/chan_advanced_workspace_test.go",
               "work/chan_advanced_acceptance_test.go",
               "work/chanlun/structure.go"}
    unexpected = sorted(set(changed) - allowed)
    if unexpected:
        raise SystemExit("unexpected M0 work tree changes: " + str(unexpected))
    tracked = git("ls-tree","-r","--name-only","-z",PIN,"--","work").decode().split("\0")
    files = sorted(p for p in tracked if p.endswith(".go"))
    if not files:
        raise SystemExit("no tracked Go sources")
    patterns = {k: re.compile(v) for k,v in PATTERNS.items()}
    inventory, matches, counts = [], [], collections.Counter()
    for path in files:
        raw = git("show", f"{PIN}:{path}")
        text = raw.decode("utf-8")
        inventory.append({"path":path,"sha256":hashlib.sha256(raw).hexdigest()})
        for n,line in enumerate(text.splitlines(),1):
            categories = [k for k,rx in patterns.items() if rx.search(line)]
            if categories:
                matches.append({"path":path,"line":n,"text":line.strip(),"categories":categories,
                                "test":path.endswith("_test.go")})
                counts.update(categories)
    out = {"baseline":PIN,"head":git("rev-parse","HEAD").decode().strip(),
           "files":inventory,"hits":matches,"counts":dict(counts),"candidateChangedPaths":changed,
           "limitations":"Lexical candidates include unrelated names/comments/tests; aliases and semantic indirect calls require manual review."}
    pathlib.Path(sys.argv[1]).write_text(json.dumps(out,indent=2,sort_keys=True)+"\n")
    print("Scanned tracked Go files:",len(inventory),"candidate lines:",len(matches))
    print("Counts:",json.dumps(counts,sort_keys=True))
    for m in matches:
        if not m["test"] and any(k in m["categories"] for k in ("legacy_fields","analysis_entry","identity_and_stores","input_and_replay")):
            print(f'{m["path"]}:{m["line"]}: {m["text"]}')
if __name__ == "__main__":
    main()
