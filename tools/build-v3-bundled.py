#!/usr/bin/env python3
"""Build explicit unsigned OpenBar candidates with a verified embedded V3 Hub."""
import hashlib
import json
import mmap
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
PIN = "7b9e22815c05ab3e3b4574cdcd10dff742d69586"
MODULE = "github.com/One-Piecs/longbridge-hub/v3/live"
TARGETS = ("darwin/arm64", "windows/amd64")


def run(*args, cwd=ROOT, env=None, capture=False):
    return subprocess.run([str(a) for a in args], cwd=cwd, env=env,
                          check=True, stdout=subprocess.PIPE if capture else None).stdout


def output(*args, cwd=ROOT):
    return run(*args, cwd=cwd, capture=True).decode().strip()


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def identity(path, commit, target, module=None):
    info = output("go", "version", "-m", path)
    lines = {line.strip() for line in info.splitlines()}
    goos, arch = target.split("/")
    for item in ("build\tvcs.revision="+commit, "build\tvcs.modified=false",
                 "build\tGOOS="+goos, "build\tGOARCH="+arch):
        require(item in lines, "wrong executable identity")
    if module:
        require("path\t"+module in lines and "build\tCGO_ENABLED=0" in lines,
                "wrong Hub module or CGO mode")
    return info


def main():
    hub, out = map(lambda p: Path(p).resolve(), sys.argv[1:3])
    require(len(sys.argv)==3 and not out.exists() and out.parent.is_dir(), "new output directory required")
    source = output("git", "rev-parse", "HEAD")
    require(re.fullmatch("[0-9a-f]{40}", source) and source == os.environ.get("GITHUB_SHA"), "wrong OpenBar source")
    require(os.environ.get("GITHUB_REF")=="refs/heads/feat/v3-unified-deployment", "not approved candidate branch")
    require(output("git", "rev-parse", "HEAD", cwd=hub)==PIN, "wrong Hub source")
    require(not output("git", "status", "--porcelain", cwd=hub), "dirty Hub source")
    require(not output("git", "status", "--porcelain"), "dirty OpenBar source")
    patch=output(sys.executable, hub/"deploy/v3/sdk-profile-candidate/patch-digest.py", cwd=hub)
    require(re.fullmatch("[0-9a-f]{64}",patch), "invalid patch digest")
    asset_dir=ROOT/"work/market/v3child/bundle"
    require(not asset_dir.exists(), "generated payload directory already exists")
    out.mkdir(mode=0o700)
    asset_dir.mkdir(mode=0o700)
    asset=asset_dir/"hub.bin"
    files=[]
    try:
        with tempfile.TemporaryDirectory(prefix="openbar-hub-build-") as tmp:
            for target in TARGETS:
                goos, arch=target.split("/")
                payload=Path(tmp)/("hub-"+goos+(".exe" if goos=="windows" else ""))
                run(sys.executable,hub/"deploy/v3/build-live.py","build",payload,"--target",target,cwd=hub)
                build=identity(payload,PIN,target,MODULE)
                require("github.com/longbridge/openapi-go\tv0.33.0" in build and "\t=>\t" in build,
                        "missing patched SDK build metadata")
                raw=payload.read_bytes()
                require(0<len(raw)<=256<<20,"invalid Hub payload size")
                sha=digest(payload)
                asset.write_bytes(raw)
                require(not output("git","status","--porcelain"),"generated asset dirtied source")
                name="OpenBar-"+goos+"-"+arch+(".exe" if goos=="windows" else "")
                binary=out/name
                env=dict(os.environ,GOOS=goos,GOARCH=arch,CGO_ENABLED="0",GOWORK="off",GOFLAGS="",GOENV="off")
                run("go","build","-buildvcs=true","-mod=readonly","-trimpath","-tags=v3bundled",
                    "-ldflags=-X candle/market/v3child.bundledSHA256="+sha,"-o",binary,".",cwd=ROOT/"work",env=env)
                app_info=identity(binary,source,target)
                # Verify actual payload bytes exist in the executable, not just
                # a declared hash, build tag or manifest assertion.
                with binary.open("rb") as fd, mmap.mmap(fd.fileno(),0,access=mmap.ACCESS_READ) as view:
                    require(view.find(raw)>=0 and view.find(sha.encode("ascii"))>=0,"embedded payload or digest missing")
                files.append(dict(name=name,target=target,bytes=binary.stat().st_size,sha256=digest(binary),
                    hub_bytes=len(raw),hub_sha256=sha,hub_go_build_info=build,go_build_info=app_info))
                asset.unlink()
        manifest=dict(schema=1,status="unsigned_embedded_ci_build_only",source_commit=source,
                      hub_commit=PIN,hub_profile_patch_sha256=patch,executables=files,
                      signed=False,release_published=False,native_validation_attested=False)
        (out/"manifest.json").write_text(json.dumps(manifest,indent=2)+"\n",encoding="utf-8")
        print("Verified embedded V3 candidate bytes; no release or automatic startup.")
    finally:
        if asset.exists():asset.unlink()
        asset_dir.rmdir()


if __name__=="__main__":
    main()
