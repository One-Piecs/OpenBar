"""Read-only GitHub development candidate evidence; never publish or sign."""
import argparse
import base64
from datetime import datetime, timezone
import json
import re
import subprocess

OPENBAR = "One-Piecs/OpenBar"
HUB = "One-Piecs/longbridge-hub"
GATES = (
    (OPENBAR, "feat/v3-research-feed", ".github/workflows/ci.yml",
     ("Test (ubuntu-latest)", "Test (windows-latest)", "Cross-compile & Tools")),
    (OPENBAR, "feat/v3-research-feed", ".github/workflows/v3-wire-contract.yml",
     ("wire-contract (ubuntu-latest)", "wire-contract (windows-latest)")),
    (HUB, "feat/v3-factor-export", ".github/workflows/v3-ci.yml",
     ("core (ubuntu-latest)", "core (windows-latest)", "sqlite (ubuntu-latest)",
      "sqlite (windows-latest)", "sdk-compile")),
)

UNIFIED_BRANCH = "feat/v3-unified-deployment"
UNIFIED_GATES = tuple((repo, UNIFIED_BRANCH, workflow, jobs)
                      for repo, branch, workflow, jobs in GATES) + (
    (OPENBAR, UNIFIED_BRANCH, ".github/workflows/v3-deployment-preflight.yml", ("contract",)),
    (HUB, UNIFIED_BRANCH, ".github/workflows/v3-linux-installer.yml", ("offline", "restore", "candidates")),
)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def api(path):
    # No shell, no mutation, no pagination beyond the explicitly bounded page.
    raw = subprocess.check_output(["gh", "api", "--method", "GET", path],
                                  timeout=30)
    require(len(raw) <= 8 << 20, "GitHub response too large")
    return json.loads(raw)


def check_run(get, gate, pin, run_id):
    repo, branch, workflow, required = gate
    root = f"repos/{repo}/actions/runs/{run_id}"
    run = get(root)
    require(run.get("id") == run_id and run.get("head_sha") == pin
            and run.get("head_branch") == branch
            and run.get("path") == workflow
            and run.get("repository", {}).get("full_name") == repo
            and run.get("head_repository", {}).get("full_name") == repo
            and run.get("event") == "push", "run identity mismatch: " + workflow)
    require(run.get("status") == "completed" and run.get("conclusion") == "success",
            "run not successful: " + workflow)
    attempt = run.get("run_attempt")
    require(type(attempt) is int and attempt >= 1, "invalid run attempt")
    page = get(f"{root}/attempts/{attempt}/jobs?per_page=100")
    jobs = page.get("jobs")
    require(isinstance(jobs, list) and page.get("total_count") == len(jobs)
            and len(jobs) <= 100, "incomplete job listing")
    result = []
    for name in required:
        found = [j for j in jobs if j.get("name") == name]
        require(len(found) == 1, "missing or duplicate gate: " + name)
        job = found[0]
        require(job.get("head_sha") == pin and job.get("run_id") == run_id
                and job.get("run_attempt") == attempt
                and job.get("status") == "completed"
                and job.get("conclusion") == "success",
                "required gate not successful: " + name)
        require(type(job.get("id")) is int and job["id"] > 0, "invalid job ID")
        result.append({"name": name, "job_id": job["id"], "conclusion": "success"})
    require(not any("macos" in j.get("name", "").lower()
                    and j.get("conclusion") != "skipped" for j in jobs),
            "unexpected native macOS development gate")
    return {"repository": repo, "workflow": workflow, "source": pin,
            "run_id": run_id, "attempt": attempt, "jobs": result}


def check_pin(get, source, hub, workflow):
    path = f"repos/{OPENBAR}/contents/{workflow}?ref={source}"
    item = get(path)
    require(item.get("encoding") == "base64" and item.get("path") ==
            workflow, "invalid wire workflow")
    encoded = item.get("content", "")
    require(isinstance(encoded, str) and len(encoded) <= 1 << 20,
            "wire workflow too large")
    wire = base64.b64decode("".join(encoded.split()), validate=True).decode("utf-8")
    # Match the exact checkout block, not a SHA merely mentioned elsewhere.
    producer = re.findall(r"(?m)^\s*repository: One-Piecs/longbridge-hub\s*\n"
                          r"\s*ref: ([0-9a-f]{40})\s*$", wire)
    require(producer == [hub], "wire producer pin mismatch")


def check_artifact(get, repo, run_id, pin, branch, name, now):
    root = f"repos/{repo}/actions/runs/{run_id}"
    listing = get(root + "/artifacts?per_page=100")
    artifacts = listing.get("artifacts")
    require(isinstance(artifacts, list) and listing.get("total_count") == len(artifacts)
            and len(artifacts) <= 100, "incomplete artifact listing")
    found = [a for a in artifacts if a.get("name") == name]
    require(len(found) == 1, "candidate artifact absent or ambiguous")
    a = found[0]
    binding = a.get("workflow_run", {})
    require(binding.get("id") == run_id and binding.get("head_sha") == pin
            and binding.get("head_branch") == branch, "artifact binding mismatch")
    require(a.get("expired") is False and type(a.get("id")) is int and a["id"] > 0
            and type(a.get("size_in_bytes")) is int and a["size_in_bytes"] > 0
            and re.fullmatch("sha256:[0-9a-f]{64}", a.get("digest", "")),
            "artifact metadata unavailable")
    expires = datetime.fromisoformat(a["expires_at"].replace("Z", "+00:00"))
    require(expires > now, "artifact expired")
    return {k: a[k] for k in ("id", "name", "digest", "size_in_bytes", "expires_at")}


def collect(get, source, hub, run_ids, now, unified=False):
    require(all(re.fullmatch("[0-9a-f]{40}", p) for p in (source, hub)), "invalid exact SHA")
    gates = UNIFIED_GATES if unified else GATES
    require(len(run_ids) == len(gates) and all(type(i) is int and i > 0 for i in run_ids)
            and len(set(run_ids)) == len(run_ids), "wrong number or duplicate run IDs")
    check_pin(get, source, hub, ".github/workflows/v3-wire-contract.yml")
    if unified:
        check_pin(get, source, hub, ".github/workflows/v3-deployment-preflight.yml")
    runs = [check_run(get, gate, source if gate[0] == OPENBAR else hub, run_id)
            for gate, run_id in zip(gates, run_ids)]
    a = check_artifact(get, OPENBAR, run_ids[0], source, gates[0][1],
                       "openbar-v3-unsigned-" + source, now)
    h = check_artifact(get, HUB, run_ids[4], hub, gates[4][1],
                       "longbridge-hub-v3-alpha-candidates", now) if unified else None
    # Detect reruns started during collection. Artifact metadata does not
    # identify an attempt; the extracted manifest must be checked separately.
    for run in runs:
        current = get(f"repos/{run['repository']}/actions/runs/{run['run_id']}")
        require(current.get("run_attempt") == run["attempt"]
                and current.get("status") == "completed"
                and current.get("conclusion") == "success"
                and current.get("head_sha") == run["source"], "run changed during collection")
    return {"schema": 2 if unified else 1, "status": "development_candidate_metadata_pass",
            "profile": "unified" if unified else "legacy",
            "required_jobs": sum(len(r["jobs"]) for r in runs),
            **({"hub_artifact": h} if unified else {}),
            "source_commit": source, "hub_wire_commit": hub,
            "collected_at": now.isoformat(), "runs": runs,
            "artifact": {k: a[k] for k in ("id", "name", "digest", "size_in_bytes", "expires_at")},
            "archive_download_verified": False, "artifact_attempt_verified": False,
            "native_macos_release_validated": False, "live_provider_validated": False,
            "release_authorized": False}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--source", required=True)
    p.add_argument("--hub", required=True)
    p.add_argument("--ci-run", required=True, type=int)
    p.add_argument("--wire-run", required=True, type=int)
    p.add_argument("--hub-run", required=True, type=int)
    p.add_argument("--profile", choices=("legacy", "unified"), default="legacy")
    p.add_argument("--deployment-run", type=int)
    p.add_argument("--installer-run", type=int)
    args = p.parse_args()
    unified = args.profile == "unified"
    if unified != (args.deployment_run is not None and args.installer_run is not None) or (not unified and (args.deployment_run is not None or args.installer_run is not None)):
        p.error("unified profile requires both extra run IDs; legacy accepts neither")
    ids = (args.ci_run, args.wire_run, args.hub_run)
    if unified:
        ids += (args.deployment_run, args.installer_run)
    try:
        report = collect(api, args.source, args.hub,
                         ids, datetime.now(timezone.utc), unified=unified)
    except (OSError, subprocess.SubprocessError, ValueError, TypeError,
            KeyError, AttributeError) as e:
        p.exit(1, f"candidate evidence rejected: {e}\n")
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
