"""Record unsigned CI build provenance. No signing, publishing or credentials."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

HUB_SHA = "daff80628f4f61b9602b7e713722596e070140c3"


def command(*args):
    return subprocess.check_output(args, text=True).strip()


def sha256(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def main():
    directory = Path(sys.argv[1]).resolve(strict=True)
    source = command("git", "rev-parse", "HEAD")
    if not re.fullmatch("[0-9a-f]{40}", source) or source != os.environ.get("GITHUB_SHA"):
        raise RuntimeError("candidate source does not match CI checkout")
    if os.environ.get("GITHUB_REF") != "refs/heads/feat/v3-unified-deployment":
        raise RuntimeError("not an approved candidate branch")
    if command("git", "status", "--porcelain", "--untracked-files=no"):
        raise RuntimeError("tracked checkout is dirty")
    wire = Path(".github/workflows/v3-wire-contract.yml").read_text(encoding="utf-8")
    deployment = Path(".github/workflows/v3-deployment-preflight.yml").read_text(encoding="utf-8")
    for workflow in (wire, deployment):
        pins = re.findall(r"(?m)^\s*repository: One-Piecs/longbridge-hub\s*\n\s*ref: ([0-9a-f]{40})\s*$", workflow)
        if pins != [HUB_SHA]:
            raise RuntimeError("pinned Hub contract changed")
    mod = Path("work/go.mod").read_text(encoding="utf-8")
    v2 = re.search(r"(?m)^\s*github\.com/One-Piecs/longbridge-hub/v2\s+(\S+)", mod)
    if not v2:
        raise RuntimeError("V2 module pin not found")
    files = []
    for name, target in (("OpenBar-darwin-arm64", "darwin/arm64"),
                         ("OpenBar-windows-amd64.exe", "windows/amd64")):
        path = directory / name
        if not path.is_file() or path.stat().st_size <= 0:
            raise RuntimeError(f"missing candidate executable: {name}")
        build = command("go", "version", "-m", str(path))
        if f"vcs.revision={source}" not in build or "vcs.modified=false" not in build:
            raise RuntimeError(f"unexpected embedded build provenance: {name}")
        files.append({"name": name, "target": target, "bytes": path.stat().st_size,
                      "sha256": sha256(path), "go_build_info": build})
    result = {"schema": 1, "status": "unsigned_ci_build_only",
              "source_commit": source, "hub_wire_commit": HUB_SHA,
              "embedded_v2_module": v2.group(1), "go_version": command("go", "version"),
              "workflow_run_id": os.environ.get("GITHUB_RUN_ID"),
              "workflow_run_attempt": os.environ.get("GITHUB_RUN_ATTEMPT"),
              "executables": files,
              "signed": False, "packaged": False, "release_published": False,
              "test_results_attested": False}
    (directory / "manifest.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
