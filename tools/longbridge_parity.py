#!/usr/bin/env python3
"""Offline official Longbridge CLI HTTP vs Hub fresh candle comparison.
Exit 0=match, 1=difference, 2=inconclusive. No credentials or network access.
"""
import argparse
import json
import sys
from datetime import datetime, timezone
from decimal import Decimal, InvalidOperation

FIELDS = ("open", "high", "low", "close", "volume")
SESSIONS = {"intraday", "pre", "post", "overnight"}


def instant(value):
    if isinstance(value, bool):
        raise ValueError("invalid timestamp")
    if isinstance(value, (int, Decimal)) or (isinstance(value, str) and value.isdigit()):
        n = Decimal(value)
        if not n.is_finite() or n != n.to_integral_value() or n <= 0:
            raise ValueError("invalid numeric timestamp")
        if n >= 100000000000:
            if n % 1000:
                raise ValueError("subsecond candle timestamp")
            n /= 1000
        return int(n)
    dt = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    if dt.tzinfo is None or dt.microsecond:
        raise ValueError("timestamp must have timezone and whole seconds")
    return int(dt.timestamp())


def stamp(t):
    return datetime.fromtimestamp(t, timezone.utc).isoformat().replace("+00:00", "Z")


def number(v):
    if isinstance(v, bool):
        raise ValueError("boolean OHLCV")
    n = Decimal(str(v))
    if not n.is_finite():
        raise ValueError("nonfinite OHLCV")
    return n


def read_rows(rows, session, start, end):
    if not isinstance(rows, list):
        raise ValueError("expected candle array")
    out = {}
    for row in rows:
        if not isinstance(row, dict):
            raise ValueError("invalid candle row")
        t = instant(row["time"] if "time" in row else row["timestamp"])
        if not start <= t < end:
            continue
        s = str(row.get("session", row.get("trade_session", ""))).lower()
        # Official CLI omits Session in explicitly requested intraday output.
        if not s and session == "intraday":
            s = "intraday"
        if s not in SESSIONS or (session == "intraday" and s != "intraday"):
            raise ValueError("unknown or incompatible session at " + stamp(t))
        if row.get("ambiguous", False):
            raise ValueError("ambiguous candle at " + stamp(t))
        k = (t, s)
        if k in out:
            raise ValueError("duplicate candle at " + stamp(t))
        vals = tuple(number(row[f]) for f in FIELDS)
        o, h, lo, c, v = vals
        if min(o, h, lo, c) <= 0 or lo > min(o, c) or h < max(o, c) or v < 0:
            raise ValueError("invalid OHLCV at " + stamp(t))
        out[k] = vals
    return out


def compare(cli, hub, symbol, period, session, adjust, start, end, min_bars=1):
    if not isinstance(hub, dict) or hub.get("fresh") is not True or hub.get("source") != "upstream":
        raise ValueError("Hub response is not attested fresh/upstream")
    for field, expected in (("symbol", symbol), ("period", period), ("session", session), ("adjust", adjust)):
        if hub.get(field) != expected:
            raise ValueError("Hub " + field + " does not match requested contract")
    a = read_rows(cli, session, start, end)
    b = read_rows(hub["candles"], session, start, end)
    if max(len(a), len(b)) < min_bars:
        raise ValueError("insufficient bars in requested window")
    changes = []
    common = 0
    for k in sorted(a.keys() | b.keys()):
        t, s = k
        result = {"time": stamp(t), "session": s}
        if k not in a:
            result["missing"] = "cli"
        elif k not in b:
            result["missing"] = "hub"
        else:
            common += 1
            result["fields"] = {f: {"cli": str(x), "hub": str(y)} for f, x, y in zip(FIELDS, a[k], b[k]) if x != y}
            if not result["fields"]:
                continue
        changes.append(result)
    if not changes and common < min_bars:
        raise ValueError("insufficient comparable bars")
    return {"symbol": symbol, "period": period, "session": session, "adjust": adjust,
            "start": stamp(start), "end_exclusive": stamp(end), "cli_bars": len(a),
            "hub_bars": len(b), "common_bars": common, "differences": changes,
            "match": not changes}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cli", required=True)
    p.add_argument("--hub", required=True)
    p.add_argument("--symbol", required=True)
    p.add_argument("--period", choices=("1m", "5m", "15m", "30m", "1h"), required=True)
    p.add_argument("--session", choices=("intraday", "all"), required=True)
    p.add_argument("--adjust", choices=("none", "forward"), default="none")
    p.add_argument("--start", required=True, help="inclusive RFC3339 candle open time")
    p.add_argument("--end", required=True, help="exclusive RFC3339 candle open time")
    p.add_argument("--min-bars", type=int, default=1)
    args = p.parse_args()
    try:
        start, end = instant(args.start), instant(args.end)
        seconds = int(args.period[:-1]) * (60 if args.period.endswith("m") else 3600)
        if start >= end or args.min_bars < 1 or end + seconds + 15 > int(datetime.now(timezone.utc).timestamp()):
            raise ValueError("invalid or not yet safely closed comparison window")
        with open(args.cli, encoding="utf-8") as f:
            cli = json.load(f, parse_float=Decimal)
        with open(args.hub, encoding="utf-8") as f:
            hub = json.load(f, parse_float=Decimal)
        report = compare(cli, hub, args.symbol, args.period, args.session, args.adjust, start, end, args.min_bars)
        print(json.dumps(report, indent=2, ensure_ascii=False))
        return 0 if report["match"] else 1
    except (OSError, KeyError, TypeError, ValueError, InvalidOperation, OverflowError) as e:
        print("inconclusive: " + str(e), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
