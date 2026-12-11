#!/usr/bin/env python3
"""M0 audit: serialize actual CChanConfig() defaults at the pinned revision.

Not the frozen Advanced profile, not an algorithm oracle, never imported by
OpenBar. Requires no market data, credentials, or production Python runtime.
"""
import enum
import json
import math
import pathlib
import subprocess
import sys

PIN = "7d123abd085e00a2949667d5fe6abfe4f6c934d7"


def encode(obj):
    if isinstance(obj, enum.Enum):
        return {"enum": type(obj).__name__, "name": obj.name, "value": encode(obj.value)}
    if isinstance(obj, float) and not math.isfinite(obj):
        if math.isinf(obj):
            return "+inf" if obj > 0 else "-inf"
        raise ValueError("NaN in reference configuration")
    if isinstance(obj, (str, int, float, bool)) or obj is None:
        return obj
    if isinstance(obj, (list, tuple)):
        return [encode(x) for x in obj]
    if isinstance(obj, dict):
        return {k: encode(v) for k, v in obj.items()}
    return {k: encode(v) for k, v in vars(obj).items()}


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: chan_advanced_default_profile.py /path/to/pinned/chan.py")
    root = pathlib.Path(sys.argv[1]).resolve()
    head = subprocess.check_output(["git", "-C", str(root), "rev-parse", "HEAD"], text=True).strip()
    if head != PIN:
        raise SystemExit(f"unexpected chan.py HEAD: {head}")
    if subprocess.check_output(["git", "-C", str(root), "status", "--porcelain", "--untracked-files=no"], text=True).strip():
        raise SystemExit("reference checkout has tracked modifications")
    sys.dont_write_bytecode = True
    sys.path.insert(0, str(root))
    from Bi.BiConfig import CBiConfig  # pyright: ignore[reportMissingImports]  # frozen chan.py reference, CI checkout only
    from ChanConfig import CChanConfig  # pyright: ignore[reportMissingImports]  # frozen chan.py reference, CI checkout only
    effective = CChanConfig()
    default_bi = CBiConfig()
    assert effective.bi_conf.bi_fx_check.name == "STRICT"
    assert effective.bi_conf.gap_as_kl is False
    assert default_bi.bi_fx_check.name == "HALF"
    assert default_bi.gap_as_kl is True
    print(json.dumps({
        "source_commit": head,
        "profile": "upstream_CChanConfig_defaults_only",
        "frozen_advanced_profile": "PENDING",
        "effective": encode(effective),
        "standalone_bi_defaults": encode(default_bi),
    }, ensure_ascii=False, sort_keys=True, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
