#!/usr/bin/env python3
"""Compare official HTTP vs Hub WS candles, offline or through a local Hub.
Exit 0=match, 1=difference, 2=inconclusive. No trading operations.
"""
import argparse
import json
import os
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, build_opener, HTTPRedirectHandler, ProxyHandler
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


def envelope_rows(payload, symbol, period, session, adjust, transport):
    if not isinstance(payload, dict) or payload.get("fresh") is not True or payload.get("source") != "upstream":
        raise ValueError(transport + " response is not attested fresh/upstream")
    for field, expected in (("symbol", symbol), ("period", period), ("session", session), ("adjust", adjust)):
        if payload.get(field) != expected:
            raise ValueError(transport + " " + field + " does not match requested contract")
    # Legacy WS /v1/kline has no transport metadata.
    if payload.get("transport", "ws") != transport:
        raise ValueError("unexpected " + transport + " transport")
    return payload["candles"]


def compare(cli, hub, symbol, period, session, adjust, start, end, min_bars=1):
    reference = "cli"
    if isinstance(cli, dict):
        cli = envelope_rows(cli, symbol, period, session, adjust, "http")
        reference = "http"
    a = read_rows(cli, session, start, end)
    b = read_rows(envelope_rows(hub, symbol, period, session, adjust, "ws"), session, start, end)
    if max(len(a), len(b)) < min_bars:
        raise ValueError("insufficient bars in requested window")
    changes = []
    common = 0
    for k in sorted(a.keys() | b.keys()):
        t, s = k
        result = {"time": stamp(t), "session": s}
        if k not in a:
            result["missing"] = reference
        elif k not in b:
            result["missing"] = "hub"
        else:
            common += 1
            result["fields"] = {f: {reference: str(x), "hub": str(y)} for f, x, y in zip(FIELDS, a[k], b[k]) if x != y}
            if not result["fields"]:
                continue
        changes.append(result)
    if not changes and common < min_bars:
        raise ValueError("insufficient comparable bars")
    return {"symbol": symbol, "period": period, "session": session, "adjust": adjust,
            "start": stamp(start), "end_exclusive": stamp(end), "reference": reference, reference + "_bars": len(a),
            "hub_bars": len(b), "common_bars": common, "differences": changes,
            "match": not changes}


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def capture(base, symbol, period, session, adjust, count, token):
    # Local only. No proxies, redirects, URL credentials or token output.
    u = urlsplit(base)
    if (u.scheme != "http" or u.hostname not in ("127.0.0.1", "::1", "localhost")
            or u.username is not None or u.password is not None or u.path not in ("", "/")
            or u.query or u.fragment or u.port is None):
        raise ValueError("Hub URL must be a local HTTP origin with explicit port")
    op = build_opener(ProxyHandler({}), NoRedirect())
    q = urlencode(dict(symbol=symbol, period=period, session=session, adjust=adjust,
                       count=count, fresh=1, priority="low"))
    results = []
    for path in ("/v1/kline/http-diagnostic", "/v1/kline"):
        req = Request(base.rstrip("/") + path + "?" + q, headers={"Authorization": "Bearer " + token} if token else {})
        try:
            with op.open(req, timeout=25) as response:
                raw = response.read(8 * 1024 * 1024 + 1)
            if len(raw) > 8 * 1024 * 1024:
                raise ValueError("response too large")
            results.append(json.loads(raw, parse_float=Decimal))
        except HTTPError as e:
            # Do not echo a vendor body or request headers.
            raise ValueError(path + " returned HTTP " + str(e.code)) from None
        except (URLError, TimeoutError):
            raise ValueError(path + " request failed or timed out") from None
    return results


def recent_window(left, right, seconds, cutoff, count):
    # Union preserves a missing tail on either side. Never select only the
    # intersection, which would hide dropped rows. Both-sides omissions
    # remain outside the scope of this transport comparison.
    times = sorted({t for row in left + right
                    if (t := instant(row["time"] if "time" in row else row["timestamp"])) + seconds + 15 <= cutoff})
    if not times:
        raise ValueError("no safely closed candles")
    selected = times[-count:]
    return selected[0], selected[-1] + 1


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cli")
    p.add_argument("--http")
    p.add_argument("--hub")
    p.add_argument("--hub-url", help="capture both transports directly from local Hub")
    p.add_argument("--count", type=int, default=200)
    p.add_argument("--recent", type=int, help="compare newest N safely closed timestamp buckets in either capture")
    p.add_argument("--symbol", required=True)
    p.add_argument("--period", choices=("1m", "5m", "15m", "30m", "1h"), required=True)
    p.add_argument("--session", choices=("intraday", "all"), required=True)
    p.add_argument("--adjust", choices=("none", "forward"), default="none")
    p.add_argument("--start", help="inclusive RFC3339 candle open time")
    p.add_argument("--end", help="exclusive RFC3339 candle open time")
    p.add_argument("--min-bars", type=int, default=1)
    args = p.parse_args()
    try:
        cutoff = int(datetime.now(timezone.utc).timestamp())
        seconds = int(args.period[:-1]) * (60 if args.period.endswith("m") else 3600)
        if not 1 <= args.count <= 1000 or args.min_bars < 1:
            raise ValueError("invalid count or min-bars")
        if args.hub_url:
            if args.cli or args.http or args.hub:
                raise ValueError("capture mode cannot be combined with files")
            cli, hub = capture(args.hub_url, args.symbol, args.period, args.session, args.adjust, args.count, os.environ.get("HUB_TOKEN", ""))
        else:
            if bool(args.cli) == bool(args.http) or not args.hub:
                raise ValueError("provide --cli or --http, plus --hub")
            with open(args.cli or args.http, encoding="utf-8") as f:
                cli = json.load(f, parse_float=Decimal)
            with open(args.hub, encoding="utf-8") as f:
                hub = json.load(f, parse_float=Decimal)
            if args.http and not isinstance(cli, dict):
                raise ValueError("HTTP diagnostic envelope required")
            if args.cli and not isinstance(cli, list):
                raise ValueError("CLI candle array required")
        if args.recent is not None:
            if args.start or args.end or not 1 <= args.recent <= args.count:
                raise ValueError("invalid recent window")
            left = envelope_rows(cli, args.symbol, args.period, args.session, args.adjust, "http") if isinstance(cli, dict) else cli
            right = envelope_rows(hub, args.symbol, args.period, args.session, args.adjust, "ws")
            start, end = recent_window(left, right, seconds, cutoff, args.recent)
            min_bars = max(args.min_bars, args.recent)
        else:
            if not args.start or not args.end:
                raise ValueError("provide --start and --end or --recent")
            start, end = instant(args.start), instant(args.end)
            if start >= end or end + seconds + 15 > cutoff:
                raise ValueError("invalid or not yet safely closed comparison window")
            min_bars = args.min_bars
        report = compare(cli, hub, args.symbol, args.period, args.session, args.adjust, start, end, min_bars)
        print(json.dumps(report, indent=2, ensure_ascii=False))
        return 0 if report["match"] else 1
    except (OSError, KeyError, TypeError, ValueError, InvalidOperation, OverflowError) as e:
        print("inconclusive: " + str(e), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
