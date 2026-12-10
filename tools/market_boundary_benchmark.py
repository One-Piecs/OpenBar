#!/usr/bin/env python3
"""Compare the same forming-projection fixture on frozen and candidate commits.

Uses detached temporary Git worktrees; no changes to tracked source or the
current checkout. Offline Go microbenchmark, not end-to-end display latency.
The baseline commit must be available locally (fetch it first if necessary).
"""
import argparse
import pathlib
import re
import statistics
import subprocess
import tempfile

BASELINE = "2cdd0df2b116fb69f1e548beb86ee81299ec6988"
SESSIONS = ("Intraday", "Pre", "Post", "Overnight")
BENCHMARK = "BenchmarkMarketVendorVisualBars"
TEMPLATE = "work/market/vendor_forming_benchmark_test.go"


def git(root, *args):
    return subprocess.check_output(["git", *args], cwd=root, text=True).strip()


def fixture_for_application(source, legacy):
    # Both versions are benchmarked through their application-level entry.
    # Only visibility and package qualification differ across the refactor.
    source = source.replace("package market", "package main", 1)
    source = source.replace('import "testing"', 'import (\n "testing"\n "candle/market"\n)', 1)
    source = source.replace("[]Bar", "[]market.Bar")
    # The fixture also contains standalone composite literals (rows[i]=Bar{...}).
    # Do not rewrite keyed fields such as VendorForming{Bar: ...}.
    source = re.sub(r"(?<![\w.])Bar(?=\s*\{)", "market.Bar", source)
    source = re.sub(r"\bVendorForming\b", "marketVendorForming", source)
    source = re.sub(r"\bVendorVisualBars\b", "marketVendorVisualBars", source)
    if legacy:
        source = re.sub(r"\bBar:", "bar:", source)
        source = re.sub(r"\bAt:", "at:", source)
    if "func " + BENCHMARK not in source:
        raise RuntimeError("benchmark template changed")
    return source


def collect(output, repeat):
    rows = {session: [] for session in SESSIONS}
    pattern = re.compile(
        r"^" + BENCHMARK +
        r"/(Intraday|Pre|Post|Overnight)-\d+\s+\d+\s+"
        r"([0-9.]+) ns/op\s+([0-9.]+) B/op\s+([0-9.]+) allocs/op",
        re.MULTILINE,
    )
    for session, ns, mem, allocs in pattern.findall(output):
        rows[session].append((float(ns), float(mem), float(allocs)))
    if any(len(samples) != repeat for samples in rows.values()):
        raise RuntimeError("missing or incomplete benchmark results")
    return {s: tuple(statistics.median(column) for column in zip(*samples))
            for s, samples in rows.items()}


def run(root, commit, directory, fixture, repeat):
    subprocess.run(["git", "worktree", "add", "--detach", str(directory), commit],
                   cwd=root, check=True)
    try:
        target = directory / "work" / "market_boundary_comparison_temp_test.go"
        target.write_text(fixture, encoding="utf-8")
        cmd = ["go", "test", "-run", "^TestMarketVisualProjectionNoopRetainsHistory$",
               "-bench", "^" + BENCHMARK + "$", "-benchmem",
               "-benchtime=300ms", "-count=" + str(repeat), "."]
        result = subprocess.run(cmd, cwd=directory / "work", text=True,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        print(result.stdout, flush=True)
        result.check_returncode()
        return collect(result.stdout, repeat)
    finally:
        subprocess.run(["git", "worktree", "remove", "--force", str(directory)],
                       cwd=root, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", default=BASELINE)
    parser.add_argument("--candidate", default="HEAD")
    parser.add_argument("--repeat", type=int, default=3)
    args = parser.parse_args()
    if args.repeat < 1:
        parser.error("--repeat must be positive")
    root = pathlib.Path(git(pathlib.Path.cwd(), "rev-parse", "--show-toplevel"))
    baseline = git(root, "rev-parse", "--verify", args.baseline + "^{commit}")
    candidate = git(root, "rev-parse", "--verify", args.candidate + "^{commit}")
    template = git(root, "show", candidate + ":" + TEMPLATE)
    with tempfile.TemporaryDirectory(prefix="market-boundary-") as work:
        directory = pathlib.Path(work)
        print("Frozen baseline:", baseline, flush=True)
        before = run(root, baseline, directory / "baseline",
                     fixture_for_application(template, True), args.repeat)
        print("Candidate:", candidate, flush=True)
        after = run(root, candidate, directory / "candidate",
                    fixture_for_application(template, False), args.repeat)
    print("Median of", args.repeat, "runs; CPU projection only")
    print("session       baseline ns/op  candidate ns/op  change %   before B/op  after B/op  allocs before/after")
    for s in SESSIONS:
        old, new = before[s], after[s]
        delta = (new[0] / old[0] - 1) * 100
        print(f"{s:12} {old[0]:14.0f} {new[0]:15.0f} {delta:8.1f}% "
              f"{old[1]:12.0f} {new[1]:11.0f} {old[2]:5.0f}/{new[2]:.0f}")
    print("No timing pass threshold: inspect machine noise and actual UI latency separately.")


if __name__ == "__main__":
    main()
