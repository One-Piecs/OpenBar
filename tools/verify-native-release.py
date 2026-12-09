#!/usr/bin/env python3
"""Refuse stale or stock local release uploads before any GitHub mutation."""
import hashlib
import json
from pathlib import Path
import runpy
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
builder = runpy.run_path(str(ROOT / "tools/build-v3-native-desktop.py"))
require = builder["require"]
verify_update = builder["verify_update"]


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def main():
    require(len(sys.argv) == 3, "usage: verify-native-release.py OUT VERSION")
    out = Path(sys.argv[1]).resolve()
    version = sys.argv[2]
    record = json.loads((out / "native-package-manifest.json").read_text())
    require(record.get("signed") is True and record.get("native_build") is True and
            record.get("hub_commit") == builder["PIN"] and
            record.get("version") == version, "wrong or unsigned Native build record")
    artifacts = record.get("artifacts", {})
    require(set(artifacts) == {"windows-amd64", "darwin-arm64"},
            "release requires both platform builds")
    for slug, rel in (("windows-amd64", "OpenBar.exe"),
                      ("darwin-arm64", "OpenBar.app/Contents/MacOS/OpenBar")):
        binary = out / slug / rel
        sha = digest(binary)
        require(artifacts[slug] == {"executable": rel, "sha256": sha},
                "Native executable changed since packaging")
        info = subprocess.check_output(["go", "version", "-m", binary], text=True)
        require("hub_native_sdk" in info and "openbar_v3_native" in info and
                builder["HUB"] in info, "not a Native build")
        verify_update(out / "release", rel, version, slug, sha)
        if slug == "windows-amd64":
            require(digest(out / "release" / "OpenBar.exe") == sha,
                    "staged executable does not match Native build")
    print("Verified signed Native full updates and Windows EXE.")


if __name__ == "__main__":
    main()
