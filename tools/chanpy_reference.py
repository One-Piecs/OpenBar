#!/usr/bin/env python3
"""Offline M0 chan.py profile / single-level synthetic smoke.

Reference-only; no production import, no market API. chan.py is MIT,
Copyright (c) 2022 Memos. No upstream implementation is vendored.
Raw observations are NOT Go expected values or first confirmation times.
"""
import argparse
import copy
import hashlib
import json
import math
import os
import pathlib
import subprocess
import sys
import time
from datetime import datetime, timezone

from chan_advanced_default_profile import encode

PIN = "7d123abd085e00a2949667d5fe6abfe4f6c934d7"
PROFILE_SHA = "9e4f58d39275be08247fdfff4aa892de84936e9880c236c8eed59be57c6d5a3f"
PROFILE_PATH = pathlib.Path(__file__).with_name("chanpy_mvp_profile.json")


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def load_profile():
    p = json.loads(PROFILE_PATH.read_text(encoding="utf-8"))
    require(len(p) == 45 and digest(p) == PROFILE_SHA, "frozen profile changed")
    return p


def verify_profile(p, cfg):
    """Verify every explicit key, including effective buy/sell/segment overrides."""
    direct = {
        "bi_algo": (cfg.bi_conf, "bi_algo"),
        "bi_strict": (cfg.bi_conf, "is_strict"),
        "bi_fx_check": (cfg.bi_conf, "bi_fx_check"),
        "gap_as_kl": (cfg.bi_conf, "gap_as_kl"),
        "bi_end_is_peak": (cfg.bi_conf, "bi_end_is_peak"),
        "bi_allow_sub_peak": (cfg.bi_conf, "bi_allow_sub_peak"),
        "seg_algo": (cfg.seg_conf, "seg_algo"),
        "left_seg_method": (cfg.seg_conf, "left_method"),
        "zs_combine": (cfg.zs_conf, "need_combine"),
        "zs_combine_mode": (cfg.zs_conf, "zs_combine_mode"),
        "one_bi_zs": (cfg.zs_conf, "one_bi_zs"),
        "zs_algo": (cfg.zs_conf, "zs_algo"),
        "macd": (cfg, "macd_config"),
    }
    bsp = {"divergence_rate", "min_zs_cnt", "bsp1_only_multibi_zs",
           "max_bs2_rate", "macd_algo", "bs1_peak", "bs_type",
           "bsp2_follow_1", "bsp3_follow_1", "bsp3_peak",
           "bsp2s_follow_2", "max_bsp2s_lv", "strict_bsp3", "bsp3a_max_zs_cnt"}
    expected_keys = set(direct) | bsp | {"macd_algo-seg", "bsp1_only_multibi_zs-seg"}
    direct.update({k: (cfg, k) for k in p if k not in expected_keys})
    from enum import Enum

    def check(obj, attr, expected, label):
        actual = getattr(obj, attr)
        if isinstance(actual, Enum):
            actual = actual.name.lower()
        if attr == "target_types":
            actual = ",".join(x.value for x in actual)
        require(type(actual) is type(expected) and actual == expected,
                f"{label}: {actual!r} != {expected!r}")

    for k, (obj, attr) in direct.items():
        check(obj, attr, p[k], k)
    for level, pair in (("bi", cfg.bs_point_conf), ("seg", cfg.seg_bs_point_conf)):
        for side, obj in (("buy", pair.b_conf), ("sell", pair.s_conf)):
            for k in sorted(bsp):
                expected = p.get(k + "-seg", p[k]) if level == "seg" else p[k]
                check(obj, "target_types" if k == "bs_type" else k, expected,
                      f"{level}.{side}.{k}")
    require(set(direct) | bsp | {"macd_algo-seg", "bsp1_only_multibi_zs-seg"} == set(p),
            "unverified explicit profile keys")


def synthetic_bars():
    # Explicitly synthetic continuous 1m input crossing UTC midnight.
    start = 1704063600000
    result = []
    for i in range(96):
        phase = i % 16
        c = 100 + (phase if phase <= 8 else 16 - phase) * 1.5 + i * 0.03
        t = start + i * 60000
        result.append({"t": t, "availableAt": t + 60000, "o": c, "h": c + 0.5,
                       "l": c - 0.5, "c": c, "v": 100 + i})
    return result


PERIODS = {"1m": (60000, "K_1M"), "5m": (300000, "K_5M"),
           "15m": (900000, "K_15M"), "1h": (3600000, "K_60M")}


def validate_bars(bars, interval="1m"):
    require(interval in PERIODS, "unsupported continuous reference interval")
    duration, _ = PERIODS[interval]
    require(isinstance(bars, list) and 1 <= len(bars) <= 5000, "invalid input count")
    last = None
    for i, b in enumerate(bars):
        t, a = b["t"], b["availableAt"]
        require(type(t) is int and type(a) is int and t > 0 and t % 1000 == 0
                and a == t + duration, f"row {i}: unsupported close label or timestamp")
        require(last is None or t == last + duration, f"row {i}: gap/order")
        o,h,l,c,v = (b[k] for k in ("o","h","l","c","v"))
        require(all(type(x) in (int,float) and math.isfinite(x) for x in (o,h,l,c,v))
                and 0 < l <= min(o,c) <= max(o,c) <= h and v >= 0, f"row {i}: OHLCV")
        last = t


def read_input(path, expected_sha):
    raw = path.read_bytes()
    require(hashlib.sha256(raw).hexdigest() == expected_sha, "input SHA256 mismatch")
    def no_duplicates(pairs):
        result = {}
        for key, val in pairs:
            require(key not in result, "duplicate JSON key: " + key)
            result[key] = val
        return result
    obj = json.loads(raw, object_pairs_hook=no_duplicates,
                     parse_constant=lambda value: (_ for _ in ()).throw(ValueError(value)))
    require(type(obj) is dict and obj.get("schemaVersion") == 1, "invalid fixture schema")
    require(obj.get("kind") in ("captured", "synthetic"), "explicit fixture kind required")
    for key in ("symbol", "interval", "session", "source", "adjustment", "provenance"):
        require(type(obj.get(key)) is str and obj[key].strip(), "missing " + key)
    require(obj.get("closedOnly") is True, "sealed input attestation required")
    bars = obj["bars"]
    # Deliberately restricted support: one continuous block with explicit close labels.
    # A capture's provenance must still be independently reviewed; not admission proof.
    validate_bars(bars, obj["interval"])
    require(len(bars) <= 400, "prefix reference bounded to 400 rows per input")
    return obj


def endpoint_metrics(raw, a, b, direction):
    """Independent endpoint-bounded formulas, not Python reference expected BSP."""
    require(0 <= a <= b < len(raw), "metric endpoints out of range")
    values = [u.macd.macd for u in raw[a:b+1]]
    directional = [abs(x) for x in values if x * direction > 0]
    return {"directional_area": sum(directional), "peak": max(directional, default=0.0),
            "full_area": sum(abs(x) for x in values), "warmupEligible": a >= 34}


def first_observations(snapshot, seen, observed_at):
    """Exact reference-record appearances, not a stable Go ID or ConfirmedAt."""
    result = []
    for layer in ("pens", "segments", "zones", "bsps"):
        for item in snapshot[layer]:
            # Exclude numerical metric values; retain reference record evidence only.
            record = {k: v for k, v in item.items() if k not in ("referenceMetrics", "endpointMetrics")}
            key = digest({"layer": layer, "record": record})
            if key not in seen:
                seen[key] = observed_at
                result.append({"layer":layer, "recordSHA256":key, "observedPrefixAt":observed_at,
                               "record":record})
    return result


def smoke(p, bars, zone_mode, metric, interval="1m"):
    from Chan import CChan
    from ChanConfig import CChanConfig
    from Common.CEnum import KL_TYPE, DATA_FIELD, AUTYPE, DATA_SRC, MACD_ALGO
    from Common.CTime import CTime
    from KLine.KLine_Unit import CKLine_Unit

    variant = copy.deepcopy(p)
    variant.update(zs_algo=zone_mode, macd_algo=metric)
    lv = getattr(KL_TYPE, PERIODS[interval][1])

    def new():
        cfg = CChanConfig(copy.deepcopy(variant))
        verify_profile(variant, cfg)
        return CChan("SYNTHETIC", lv_list=[lv], config=cfg,
                     data_src=DATA_SRC.CSV, autype=AUTYPE.NONE)

    def unit(i):
        b = bars[i]
        d = datetime.fromtimestamp(b["availableAt"] // 1000, tz=timezone.utc)
        # chan.py intraday labels are close times; OpenBar raw labels stay in bars.
        ct = CTime(d.year,d.month,d.day,d.hour,d.minute,d.second,auto=False)
        require(int(ct.ts * 1000) == b["availableAt"], "CTime conversion mismatch")
        u = CKLine_Unit({DATA_FIELD.FIELD_TIME: ct, DATA_FIELD.FIELD_OPEN: b["o"],
                         DATA_FIELD.FIELD_HIGH: b["h"], DATA_FIELD.FIELD_LOW: b["l"],
                         DATA_FIELD.FIELD_CLOSE: b["c"], DATA_FIELD.FIELD_VOLUME: b["v"]})
        u.set_idx(i)
        return u

    def point(u, price):
        i = u.idx
        require(0 <= i < len(bars), "endpoint out of raw range")
        require(int(u.time.ts * 1000) == bars[i]["availableAt"], "endpoint time mismatch")
        return {"index": i, "t": bars[i]["t"], "price": price}

    def leg(x):
        return {"index": x.idx, "from": point(x.get_begin_klu(), x.get_begin_val()),
                "to": point(x.get_end_klu(), x.get_end_val()),
                "direction": x.dir.name, "sure": x.is_sure, "owner": x.seg_idx}

    def snapshot(ch, n):
        k = ch[0]
        raw = list(k.klu_iter())
        require([u.idx for u in raw] == list(range(n)), "raw indices not preserved")
        for i,u in enumerate(raw):
            require(int(u.time.ts * 1000) == bars[i]["availableAt"]
                    and (u.open,u.high,u.low,u.close) == tuple(bars[i][f] for f in ("o","h","l","c"))
                    and u.trade_info.metric[DATA_FIELD.FIELD_VOLUME] == bars[i]["v"],
                    "raw bar mapping mismatch")
        pens = []
        for b in k.bi_list:
            item = leg(b)
            a, e = item["from"]["index"], item["to"]["index"]
            item["referenceMetrics"] = {m: b.cal_macd_metric(getattr(MACD_ALGO, m.upper()), False)
                                        for m in ("full_area", "peak", "slope")}
            item["endpointMetrics"] = endpoint_metrics(raw, a, e, 1 if b.is_up() else -1)
            hi = max(item["from"]["price"], item["to"]["price"])
            item["endpointMetrics"]["slope"] = abs(item["to"]["price"]-item["from"]["price"])/hi/(e-a+1)
            pens.append(item)
        segs = [dict(leg(s), firstPen=s.start_bi.idx, lastPen=s.end_bi.idx) for s in k.seg_list]
        zones = [{"firstPen": z.begin_bi.idx, "lastPen": z.end_bi.idx,
                  "members": [b.idx for b in z.bi_lst],
                  "entry": None if z.bi_in is None else z.bi_in.idx,
                  "exit": None if z.bi_out is None else z.bi_out.idx,
                  "ZD": z.low, "ZG": z.high, "DD": z.peak_low, "GG": z.peak_high,
                  "sure": z.is_sure} for z in k.zs_list]
        bsps = [{"pen": b.bi.idx, "index": b.klu.idx, "isBuy": b.is_buy,
                 "types": [t.value for t in b.type],
                 "related": None if b.relate_bsp1 is None else b.relate_bsp1.klu.idx}
                for b in k.bs_point_lst.getSortedBspList()]
        return {"pens": pens, "segments": segs, "zones": zones, "bsps": bsps,
                "fractals": [{"mergedIndex": c.idx, "type": c.fx.name,
                              "rawIndices": [u.idx for u in c.lst],
                              "point": point(c.get_peak_klu(c.fx.name == "TOP"), c.high if c.fx.name == "TOP" else c.low)}
                             for c in k if c.fx.name != "UNKNOWN"],
                "macd": [u.macd.macd for u in raw]}

    step = new()
    prefixes = []
    seen_step, seen_fresh = {}, {}
    observed_step, observed_fresh = [], []
    for n in range(1, len(bars)+1):
        step.trigger_load({lv: [unit(n-1)]})
        fresh = new()
        fresh.trigger_load({lv: [unit(i) for i in range(n)]})
        a, b = snapshot(step,n), snapshot(fresh,n)
        observed_step.extend(first_observations(a, seen_step, bars[n-1]["availableAt"]))
        observed_fresh.extend(first_observations(b, seen_fresh, bars[n-1]["availableAt"]))
        prefixes.append({"n":n,"observedPrefixAt":bars[n-1]["availableAt"],
                         "step":a,"fresh":b,"equal":a==b})
    return {"zoneMode":zone_mode,"referenceMetric":metric,"configSHA256":digest(variant),
            "prefixes":prefixes,"firstReferenceRecordObservations":{"step":observed_step,"fresh":observed_fresh},
            "differentPrefixes":[x["n"] for x in prefixes if not x["equal"]]}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("reference", type=pathlib.Path)
    parser.add_argument("output", type=pathlib.Path)
    parser.add_argument("--input", type=pathlib.Path)
    parser.add_argument("--input-sha256")
    args = parser.parse_args()
    require(bool(args.input) == bool(args.input_sha256), "--input and --input-sha256 must be paired")
    root = args.reference.resolve()
    head = subprocess.check_output(["git","-C",str(root),"rev-parse","HEAD"], text=True).strip()
    require(head == PIN, "wrong reference SHA")
    require(not subprocess.check_output(["git","-C",str(root),"status","--porcelain"],
                                        text=True).strip(), "dirty reference checkout")
    os.environ["TZ"] = "UTC"
    time.tzset()
    sys.dont_write_bytecode = True
    sys.path.insert(0,str(root))
    from ChanConfig import CChanConfig
    p = load_profile()
    cfg = CChanConfig(copy.deepcopy(p))
    verify_profile(p,cfg)
    args.output.mkdir(parents=True, exist_ok=True)

    def write(name, obj):
        path = args.output / name
        path.write_text(json.dumps(obj,sort_keys=True,indent=2,allow_nan=False)+"\n",encoding="utf-8")
        return hashlib.sha256(path.read_bytes()).hexdigest()

    files = {}
    files["effective-profile.json"] = write("effective-profile.json", {
        "referenceCommit":head,"explicitProfileSHA256":PROFILE_SHA,
        "verifiedExplicitKeys":len(p),"python":sys.version,"effective":encode(cfg)})
    fixture = (read_input(args.input, args.input_sha256) if args.input else
               {"schemaVersion":1,"kind":"synthetic","symbol":"SYNTHETIC","interval":"1m",
                "session":"synthetic","source":"deterministic generator","adjustment":"none",
                "provenance":"built-in 96-bar smoke","closedOnly":True,"bars":synthetic_bars()})
    bars = fixture["bars"]
    validate_bars(bars, fixture["interval"])
    input_name = fixture["kind"] + "-input.json"
    files[input_name] = write(input_name, fixture)
    variants = []
    for mode in ("normal","over_seg"):
        for metric in ("full_area","peak","slope"):
            result = smoke(p,bars,mode,metric,fixture['interval'])
            filename = f"smoke-{mode}-{metric}.json"
            files[filename] = write(filename,result)
            variants.append({"file":filename,"prefixCount":len(result["prefixes"]),
                             "differentPrefixes":result["differentPrefixes"]})
    write("manifest.json",{"schemaVersion":1,"referenceCommit":head,"algorithmVersion":"advanced-mvp/1.0.0",
                           "profileSHA256":PROFILE_SHA,"inputSHA256":files[input_name],
                           "originalInputSHA256":args.input_sha256,
                           **{k:fixture[k] for k in ("kind","symbol","interval","session","source","adjustment","provenance")},
                           "purpose":"M0 reference observations; not G1/G2 matched fixtures or captured admission proof",
                           "variants":variants,"files":files})
    print(f"Verified {len(p)} explicit keys; {len(variants)} variants; {len(bars)} prefixes each")
    print(json.dumps(variants,sort_keys=True))


if __name__ == "__main__":
    main()
