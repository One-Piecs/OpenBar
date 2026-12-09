#!/usr/bin/env python3
"""Build unsigned ordinary-launch Native desktop packages from a pinned Hub."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile
import tarfile

ROOT = Path(__file__).resolve().parents[1]
CHECK = runpy.run_path(str(ROOT / "tools/check-v3-native-module.py"))
PIN = CHECK["PIN"]
HUB = CHECK["HUB"]
SDK = CHECK["SDK"]
PROTOCOL = CHECK["PROTOCOL"]
TAGS = "hub_native_sdk,openbar_v3_native"
ENV = dict(CHECK["ENV"])
ENV.pop("MYGO_UPDATER_PRIVATE_KEY", None)


def run(*args, cwd=ROOT, env=ENV, capture=False):
    return subprocess.run(
        [str(a) for a in args], cwd=cwd, env=env, check=True,
        stdout=subprocess.PIPE if capture else None,
    ).stdout


def require(ok, message):
    if not ok:
        raise ValueError(message)


def prepare(hub, work, patched):
    require(run("git", "rev-parse", "HEAD", cwd=hub, capture=True).decode().strip() == PIN,
            "incorrect Hub source pin")
    require(not run("git", "status", "--porcelain", cwd=hub, capture=True).strip(),
            "dirty Hub checkout")
    patched.mkdir()
    runpy.run_path(str(hub / "deploy/v3/build-live.py"))["prepare"](patched)
    run("go", "mod", "edit", "-require=" + HUB + "@v3.0.0",
        "-replace=" + HUB + "=" + hub.as_posix(),
        "-replace=" + SDK + "=" + (patched / "sdk").as_posix(),
        "-replace=" + PROTOCOL + "=" + (patched / "protocol").as_posix(), cwd=work)
    run("go", "mod", "tidy", cwd=work)
    for module, version, directory in (
        (HUB, "v3.0.0", hub),
        (SDK, "v0.33.0", patched / "sdk"),
        (PROTOCOL, "v0.5.0", patched / "protocol"),
    ):
        info = json.loads(run("go", "list", "-m", "-json", module,
                              cwd=work, capture=True))
        require(info.get("Version") == version and
                Path(info["Replace"]["Dir"]).resolve() == directory.resolve(),
                "incorrect module selected: " + module)


def verify(binary, hub, patched):
    require(binary.is_file(), "desktop executable missing: " + str(binary))
    info = run("go", "version", "-m", binary, capture=True).decode()
    require("openbar_v3_native" in info and "hub_native_sdk" in info,
            "MyGo did not build the verified Native tags")
    lines = [line.strip().split() for line in info.splitlines()]
    for module, version, directory in (
        (HUB, "v3.0.0", hub),
        (SDK, "v0.33.0", patched / "sdk"),
        (PROTOCOL, "v0.5.0", patched / "protocol"),
    ):
        found = False
        for i, row in enumerate(lines[:-1]):
            if row[:3] == ["dep", module, version]:
                replacement = lines[i + 1]
                found = (len(replacement) >= 2 and replacement[0] == "=>" and
                         Path(replacement[1]).resolve() == directory.resolve())
                break
        require(found, "binary missing pinned replacement: " + module)
    return hashlib.sha256(binary.read_bytes()).hexdigest()


def verify_update(package, rel, version, slug, sha):
    archive = package / f"openbar-{version}-{slug}.tar.gz"
    manifest = package / f"update-{slug}.json"
    require(archive.is_file() and manifest.is_file(), "missing signed update artifacts")
    data = json.loads(manifest.read_text(encoding="utf-8"))
    require(data.get("version") == version and bool(data.get("signature")),
            "missing version or signature in update manifest")
    with tarfile.open(archive, "r:gz") as tar:
        entries = [item for item in tar if item.isfile() and
                   (item.name == rel or item.name.endswith("/" + rel))]
        require(len(entries) == 1, "update payload executable missing or ambiguous")
        with tar.extractfile(entries[0]) as binary:
            digest = hashlib.file_digest(binary, "sha256").hexdigest()
        require(digest == sha, "update payload differs from verified Native executable")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hub", help="pinned checkout or auto to fetch pinned source")
    parser.add_argument("mygo", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--signed", action="store_true")
    parser.add_argument("--skip-dmg", action="store_true")
    parser.add_argument("--platform", default="darwin/arm64,windows/amd64")
    args = parser.parse_args()
    mygo, out = args.mygo.resolve(), args.out.resolve()
    signed = args.signed
    targets = args.platform.split(",")
    allowed = {"windows/amd64": "OpenBar.exe",
               "darwin/arm64": "OpenBar.app/Contents/MacOS/OpenBar"}
    require(bool(targets) and len(set(targets)) == len(targets) and
            all(t in allowed for t in targets), "unsupported or duplicate target")
    require(mygo.is_file() and not any((out / t.replace("/", "-")).exists() for t in targets),
            "missing MyGo or platform output already exists")
    key = os.environ.get("MYGO_UPDATER_PRIVATE_KEY", "")
    require(not signed or bool(key), "signed build requires updater key")
    original = {p: (ROOT / "work" / p).read_bytes() for p in ("go.mod", "go.sum", "mygo.json")}
    source_commit = run("git", "rev-parse", "HEAD", capture=True).decode().strip()
    manifest = {"source_commit": source_commit, "hub_commit": PIN, "native_build": True, "signed": signed,
                "production_ready": False, "artifacts": {}}
    with tempfile.TemporaryDirectory(prefix="openbar-native-packages-") as tmp:
        temp = Path(tmp)
        hub = temp / "hub" if args.hub == "auto" else Path(args.hub).resolve()
        if args.hub == "auto":
            hub.mkdir()
            run("git", "init", "--quiet", cwd=hub)
            run("git", "fetch", "--depth=1",
                "https://github.com/One-Piecs/longbridge-hub.git", PIN, cwd=hub)
            run("git", "checkout", "--detach", "FETCH_HEAD", cwd=hub)
        patched = temp / "patched"
        # Each MyGo target gets its own staged work tree: generated source,
        # resource metadata and output never touch the original checkout.
        stage = temp / "source"
        shutil.copytree(ROOT / "work", stage / "work")
        shutil.copytree(ROOT / "licenses", stage / "licenses")
        for name in ("LICENSE", "CHANGELOG.fork.md"):
            shutil.copyfile(ROOT / name, stage / name)
        work = stage / "work"
        prepare(hub, work, patched)
        config = json.loads((work / "mygo.json").read_text(encoding="utf-8"))
        # Unsigned candidates cannot be offered as updater payloads. Disable
        # the updater only in this staged test configuration.
        if not signed:
            config.pop("updates", None)
            (work / "mygo.json").write_text(json.dumps(config, indent=2) + "\n",
                                            encoding="utf-8")
        build_env = dict(ENV, GOFLAGS="-mod=readonly -tags=" + TAGS)
        if signed:
            build_env["MYGO_UPDATER_PRIVATE_KEY"] = key
        manifest["version"] = config["version"]
        for target in targets:
            rel = allowed[target]
            slug = target.replace("/", "-")
            tree = temp / slug
            shutil.copytree(stage, tree)
            flags = ["build", "-skip-installer", "-platform", target]
            if args.skip_dmg or sys.platform != "darwin":
                flags.append("-skip-dmg")
            run(mygo, *flags, cwd=tree / "work", env=build_env)
            package = tree / "outputs" / slug
            binary = package / rel
            sha = verify(binary, hub, patched)
            if signed:
                verify_update(package, rel, config['version'], slug, sha)
            for f in package.rglob("*"):
                require(not ((f.is_file() or f.is_symlink()) and
                             f.name.lower() in ("longbridge-hub", "longbridge-hub.exe")),
                        "unexpected external Hub executable in package: " + str(f))
            shutil.copytree(package, out / slug, symlinks=True)
            manifest["artifacts"][slug] = {"executable": rel, "sha256": sha}
        # The auto checkout is owned by this TemporaryDirectory.
        # Verify it before cleanup, including the external-checkout path.
        require(not run("git", "status", "--porcelain", cwd=hub, capture=True).strip(),
                "Hub checkout changed")
    require(all((ROOT / "work" / p).read_bytes() == b for p, b in original.items()),
            "tracked desktop configuration changed")
    (out / "native-package-manifest.json").write_text(
        json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print("Native desktop packages verified; no publication by builder.")


if __name__ == "__main__":
    main()
