#!/usr/bin/env python3
"""Offline P5 compatibility gate; no changes to the application's Go module."""
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PIN = "c6a5a41b7f63bc43e2c9fb74b16f7a9b7f48c3d5"
HUB = "github.com/One-Piecs/longbridge-hub/v3"
SDK = "github.com/longbridge/openapi-go"
PROTOCOL = "github.com/longbridge/openapi-protocol/go"
ENV = dict(os.environ, GOWORK="off", GOFLAGS="", GOENV="off")
for key in ("GOOS", "GOARCH", "CGO_ENABLED", "GOEXPERIMENT", "GOAMD64", "GOARM64"):
    ENV.pop(key, None)


def run(*args, cwd=ROOT, capture=False):
    return subprocess.run(
        [str(arg) for arg in args], cwd=cwd, env=ENV, check=True,
        stdout=subprocess.PIPE if capture else None,
    ).stdout


def require(ok, message):
    if not ok:
        raise ValueError(message)


def module_info(directory, module):
    return json.loads(run("go", "list", "-m", "-json", module,
                          cwd=directory, capture=True))


def main():
    require(len(sys.argv) == 2, "usage: check-v3-native-module.py PINNED_HUB")
    hub = Path(sys.argv[1]).resolve()
    require(run("git", "rev-parse", "HEAD", cwd=hub, capture=True).decode().strip() == PIN,
            "wrong Hub candidate revision")
    require(not run("git", "status", "--porcelain", cwd=hub, capture=True).strip(),
            "dirty Hub checkout")
    sources = [ROOT / "work/market/v3feed" / name for name in (
        "client.go", "native_client.go", "native_client_test.go",
        "sync.go", "sync_plan.go", "quote.go", "quote_sse.go", "permissions.go",
        "native_sync.go", "native_market.go", "native_market_test.go",
        "factor_http.go", "raw_roll.go", "market_client.go",
        "native_projection.go", "native_projection_test.go",
        "local_owner.go", "local_owner_verified.go", "local_owner_stock.go",
        "local_owner_test.go", "raw_daily.go", "native_desktop_candles.go", "desktop_candle_event.go", "desktop_candle_event_test.go")]
    sources.extend(ROOT / "work" / name for name in (
        "v3_chart_feed.go", "main.go", "app.go", "settings_view.go",
        "v3_remote.go", "v3_quote_display.go", "v3_quote_sse.go",
        "v3_permission_view.go", "v3_quote_watch_owner.go",
        "v3_native_launch.go", "v3_native_launch_test.go",
        "v3_native_oauth.go", "v3_native_oauth_test.go", "v3_desktop_route.go",
        "settings.go", "bundle.go", "listed_app_test.go", "v3_native_start.go", "v3_native_start_test.go", "v3_chart_auto_sync.go", "v3_chart_daily_raw.go", "v3_chart_daily_raw_test.go", "v3_desktop_fallback.go", "v3_desktop_fallback_test.go", "cell.go", "view.go", "v3_native_minute.go", "v3_native_minute_test.go", "v3_native_desktop_chart.go", "v3_native_desktop_chart_test.go"))
    sources.append(ROOT / "work/market/longbridge_embedded.go")
    sources.extend(ROOT / "work/market" / name for name in ("longbridge_grouped.go", "longbridge_grouped_test.go"))
    sources.append(ROOT / "work/lang/en_native_desktop.go")
    require(not run("gofmt", "-l", *sources, capture=True).strip(),
            "native adapter Go sources must be gofmt clean")
    original = {name: (ROOT / "work" / name).read_bytes()
                for name in ("go.mod", "go.sum")}
    # Reuse the pinned Hub builder's checksum verification, patch anchors
    # and gofmt. No unverified SDK download or stock fallback on failure.
    builder = runpy.run_path(str(hub / "deploy/v3/build-live.py"))
    with tempfile.TemporaryDirectory(prefix="openbar-native-module-") as temp:
        work = Path(temp)
        patched = work / "patched"
        patched.mkdir()
        builder["prepare"](patched)
        probe = work / "probe"
        probe.mkdir()
        for name, data in original.items():
            (probe / name).write_bytes(data)
        run("go", "mod", "edit", "-require=" + HUB + "@v3.0.0",
            "-replace=" + HUB + "=" + hub.as_posix(),
            "-replace=" + SDK + "=" + (patched / "sdk").as_posix(),
            "-replace=" + PROTOCOL + "=" + (patched / "protocol").as_posix(),
            cwd=probe)
        test = probe / "native_module_test.go"
        shutil.copyfile(ROOT / "tools/v3-native-module-smoke.go.txt", test)
        run("gofmt", "-w", test, cwd=probe)
        run("go", "test", "-mod=mod", "-race", "-count=1", "-tags=hub_native_sdk", ".", cwd=probe)
        for module, version, location in (
            (SDK, "v0.33.0", patched / "sdk"),
            (PROTOCOL, "v0.5.0", patched / "protocol"),
        ):
            info = module_info(probe, module)
            require(info.get("Version") == version and
                    Path(info["Replace"]["Dir"]).resolve() == location.resolve(),
                    "unexpected selected dependency or replacement: " + module)
        # Compile and exercise real OpenBar market packages with the same
        # dependency graph, not just an isolated import of Native Engine.
        mod = work / "candidate.mod"
        shutil.copyfile(probe / "go.mod", mod)
        shutil.copyfile(probe / "go.sum", work / "candidate.sum")
        run("go", "test", "-modfile=" + str(mod), "-mod=mod",
            "-race", "-count=1", "-tags=hub_native_sdk,openbar_v3_native",
            "./market", "./market/v3feed", "./market/v3child", cwd=ROOT / "work")
        run("go", "vet", "-modfile=" + str(mod), "-mod=mod",
            "-tags=hub_native_sdk,openbar_v3_native", "./market/...", cwd=ROOT / "work")
        # Windows can execute desktop tests; Linux also cross-compiles the
        # actual Native desktop binary without consuming a macOS runner.
        if os.name == "nt" or sys.platform == "darwin":
            run("go", "test", "-modfile=" + str(mod), "-mod=mod",
                "-count=1", "-tags=hub_native_sdk,openbar_v3_native",
                ".", cwd=ROOT / "work")
        else:
            subprocess.run(
                ["go", "build", "-modfile=" + str(mod), "-mod=mod",
                 "-tags=hub_native_sdk,openbar_v3_native", "-o",
                 str(work / "OpenBar-native.exe"), "."],
                cwd=ROOT / "work", env=dict(ENV, GOOS="windows", GOARCH="amd64"),
                check=True)
    require(all((ROOT / "work" / name).read_bytes() == data for name, data in original.items()),
            "tracked application module changed")
    require(not run("git", "status", "--porcelain", cwd=hub, capture=True).strip(),
            "Hub checkout changed")
    print("P5 native module compatibility candidate passed; no route switch or release.")


if __name__ == "__main__":
    main()
