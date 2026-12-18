# Trade Indicator — OpenBar port (candidate)

Source: https://github.com/Chovy-King/trade-indicator/tree/a370f353306c46770a0c26828639490ce9e3dd82
Target engine: https://github.com/One-Piecs/OpenBar/tree/6e03b1cb7098a8a442dc2cc87e786843f8a52695 (release/fork)

Five standalone Pine v6 scripts; no app or Hub changes. Original SPDX MIT headers retained. Original parameters, presets, signals, SL/TP levels and strategy orders retained. Indicator historical hover detail is unavailable in this engine; labels show BUY/SELL and TP1/TP2/SL/TIME instead. Latest-signal tables and alerts remain. String-based level tags are replaced with integer enums; filter lists are joined as strings. Date bounds are exact UTC millisecond literals; OpenBar input.time is fixedNum, not an editable date picker.

## Verification status
Static adaptation only; no successful pinecheck run or TradingView parity claim. Compile and runtime errors, security aggregation, bar-close/replay behavior, label rendering and partial exits must be checked before use. BTC/GOLD presets are not optimized for US equities or 1m/5m.

Run from the OpenBar checkout at the target ref, with the scripts directory available:

```sh
cd work
for f in ../examples/trade-indicator-openbar/*.pine; do
  echo "=== $f ==="
  go run ./cmd/pinecheck -bars 2000 "$f" || exit 1
done
```

The synthetic checker uses 1h bars and does not prove lower-timeframe or fill parity. For actual use, copy the full individual script to the OpenBar Pine editor, save and add it. No release/main modification is needed.
