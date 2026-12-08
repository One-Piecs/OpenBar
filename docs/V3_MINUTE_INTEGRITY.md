# V3 minute integrity (development)

The V3 ordinary chart uses pinned snapshots and ordered revisions, not legacy
chart.merge. Binance, Yahoo and V2 paths are unchanged. The raw checkpoint gate
now rejects finality downgrades and receipt regressions in revision pages
and rolling replacements. Accept confirmed corrections even when OHLCV shrinks.
The whole revision page is rejected, not partially applied. A rolling snapshot
may not drop any row in the overlap. Older rows outside the requested rolling
window may intentionally leave the projection. Factor changes are separate
from raw revision authority.

Current limitations: date-v1 raw observations do not carry confirmed finality.
These checks cannot establish source completeness or prove that a newer
unknown observation is economically complete. On invalid revisions the
ordinary chart currently fails closed, clearing data rather than publishing
stale analysis. Factor window end can prevent adoption of newer minutes.
The Hub refresh unit is not yet wired to live lifecycle. Next gates include
bounded acquisition, factor-aware advancing chart windows, explicit stale
display, missing-range repair and confirmed provider authority. Do not alter
legacy merge or claim live parity from this development gate.

## Bounded acquisition integration and chart quarantine

Hub now has an explicit opt-in bounded owner runner for regular raw date-v1. OpenBar continues to consume revision data, not a provider push. With existing OPENBAR_V3_ALLOW_FACTOR_ROLL=1, minute chart sessions check for a registered factor successor every existing 30-second tick (maximum 120 checks); native periods retain the previous cadence. No new authority, no extrapolation, no automatic registration. A session with an explicitly required pin cannot adopt a different one. Same-pin sync reload now uses rolling snapshot validation before replacement.

On terminal revision failure the last accepted visible bars move into a separate display-only buffer; the regular candle series, shared projection and derived series are cleared, replay revoked, and retry requires opening a new chart. A muted preview of at most 120 candles is drawn without price mapping, indicators or chart interactions. This is not a live chart or a current analytical input. No change to Binance/Yahoo/V2 merge. No real-data continuity or full desktop acceptance yet.

## Explicit integrity diagnostics

Add -minute-integrity to the existing V3 Doctor with an explicit regular 1m symbol. It reads authenticated /v3/candle-quality and the first 100 dataset-scoped /v3/repairs tasks, verifies the dataset and required counters, and reports counts only. The repair page is not a full queue if more_tasks is true. Repository-wide process counters are not per-symbol counts. An unresolved task is not proof of a lost trade; reference_verified is not proof of a live stream. No provider requests, no repair execution, no automatic UI calls. Hub diagnostics are optional and older servers can still use the ordinary Doctor. No change to default chart routing.
