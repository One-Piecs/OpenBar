"""Offline integrity check of an extracted, unsigned CI candidate directory."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import stat

TARGETS = {"OpenBar-darwin-arm64": ("darwin", "arm64"),
           "OpenBar-windows-amd64.exe": ("windows", "amd64")}
MAX_BINARY = 256 << 20
MAX_MANIFEST = 1 << 20


def require(condition, message):
    if not condition:
        raise ValueError(message)


def regular(path, limit):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and not path.is_symlink(),
            f"not a regular file: {path.name}")
    require(0 < info.st_size <= limit, f"size outside limit: {path.name}")
    return info.st_size


def digest(path, expected):
    h = hashlib.sha256()
    total = 0
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            total += len(chunk)
            require(total <= expected, f"file grew: {path.name}")
            h.update(chunk)
    require(total == expected, f"file length changed: {path.name}")
    return h.hexdigest()


def unique_object(pairs):
    result = {}
    for k, v in pairs:
        require(k not in result, "duplicate manifest field: " + k)
        result[k] = v
    return result


def verify(directory, source, hub):
    for pin in (source, hub):
        require(re.fullmatch("[0-9a-f]{40}", pin), "invalid commit pin")
    directory = Path(directory)
    require(directory.is_dir() and not directory.is_symlink(), "not a trusted directory")
    require({p.name for p in directory.iterdir()} == set(TARGETS) | {"manifest.json"},
            "unexpected candidate directory contents")
    path = directory / "manifest.json"
    regular(path, MAX_MANIFEST)
    with path.open("rb") as f:
        raw = f.read(MAX_MANIFEST + 1)
    require(len(raw) <= MAX_MANIFEST, "manifest exceeds limit")
    m = json.loads(raw, object_pairs_hook=unique_object)
    require(isinstance(m, dict), "manifest must be an object")
    require(type(m.get("schema")) is int and m["schema"] == 1 and
            m.get("status") == "unsigned_ci_build_only", "unexpected manifest schema/status")
    require(m.get("source_commit") == source and m.get("hub_wire_commit") == hub,
            "source or Hub pin mismatch")
    for key in ("signed", "packaged", "release_published", "test_results_attested"):
        require(m.get(key) is False, "unexpected status: " + key)
    files = m.get("executables")
    require(isinstance(files, list) and len(files) == len(TARGETS), "unexpected file count")
    seen = set()
    for entry in files:
        require(isinstance(entry, dict), "invalid file record")
        name = entry.get("name")
        require(isinstance(name, str) and name in TARGETS and name not in seen,
                "unexpected or duplicate executable")
        seen.add(name)
        goos, goarch = TARGETS[name]
        require(entry.get("target") == f"{goos}/{goarch}", "target mismatch")
        size = regular(directory / name, MAX_BINARY)
        require(type(entry.get("bytes")) is int and entry["bytes"] == size, "size mismatch")
        pin = entry.get("sha256")
        require(isinstance(pin, str) and re.fullmatch("[0-9a-f]{64}", pin), "invalid file digest")
        require(digest(directory / name, size) == pin, "file digest mismatch: " + name)
        info = entry.get("go_build_info")
        require(isinstance(info, str), "missing recorded Go build info")
        lines = {line.strip() for line in info.splitlines()}
        for key in (f"build\tvcs.revision={source}", "build\tvcs.modified=false",
                    f"build\tGOOS={goos}", f"build\tGOARCH={goarch}"):
            require(key in lines, "recorded build metadata mismatch: " + key)
    return m


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("directory", type=Path)
    p.add_argument("--source", required=True)
    p.add_argument("--hub", required=True)
    args = p.parse_args()
    try:
        verify(args.directory, args.source, args.hub)
    except (OSError, ValueError, TypeError, RecursionError) as e:
        p.exit(1, f"candidate rejected: {e}\n")
    print("PASS: unsigned candidate contents match supplied pins and manifest; not release authorization")


if __name__ == "__main__":
    main()
