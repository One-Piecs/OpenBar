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
