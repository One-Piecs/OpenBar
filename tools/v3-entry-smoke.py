"""Bounded, credential-free executable entry smoke; never open normal UI."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def main():
    exe = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="openbar-entry-") as tmp:
        env = dict(os.environ)
        for key in list(env):
            if key.upper().startswith(("LB_HUB_", "OPENBAR_V3_", "OPENBAR_LONGBRIDGE_")):
                env.pop(key, None)
        for key in ("HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"):
            env[key] = tmp

        def invoke(args, expected, marker):
            proc = subprocess.run([str(exe), *args], cwd=tmp, env=env,
                                  capture_output=True, timeout=20)
            data = proc.stdout + proc.stderr
            if proc.returncode != expected or marker.encode() not in data:
                raise RuntimeError(f"entry failed: {args}, exit={proc.returncode}")

        for mode in ("v3-research-preview", "v3-research-workspace",
                     "v3-journal", "v3-research-replay", "v3-replay-workspace"):
            invoke(["--" + mode, "-h"], 0, "Usage of " + mode + ":")
        for args in (["--v3-research-workspce"], ["-v3-journal"],
                     ["--research-preveiw"], ["ordinary", "--v3-research-preview"]):
            invoke(args, 2, "Normal startup not attempted")
        # Missing explicit inputs cannot fall back into normal startup.
        invoke(["--v3-research-preview"], 1, "requires -allow-persist")
        invoke(["--v3-journal"], 1, "invalid journal action/options")
        invoke(["--v3-research-replay"], 1, "require -journal")
        print("V3 entry smoke: PASS (isolated temporary profile, bounded subprocesses)")


if __name__ == "__main__":
    main()
