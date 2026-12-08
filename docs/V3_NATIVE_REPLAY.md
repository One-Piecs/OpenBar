# V3 native logical replay

Run from work/:
```sh
go run . --v3-research-replay -journal "$JOURNAL_FILE" -sha256 "$JOURNAL_SHA256" -sequence 2
```
Requires an independently trusted exact journal pin. No network, token,
settings, checkpoint creation, or live provider call. Sequence 0 selects
the last record. Existing journal library capture/export is required;
capture CLI is now available as --v3-journal; replay GUI is available as --v3-replay-workspace. See V3_CAUSAL_JOURNAL.md.

The output wrapper binds the exact journal digest, sequence, local observed
time, kind, raw identity/range/cursor/generation, resync and more flags,
algorithm build and geometry parameters. An unavailable projection or gap
returns explicit status and null geometry, not an invented factor.
For available projection, recompute native Chan/Wave and descriptive Fusion
from that exact stage. The nested geometry mode is
recorded_observation_geometry_only and factor_origin is
journal_recorded_selection. The nested evaluated_at field is the recorded
input cutoff, NOT historical execution/publication evidence. PineCurrent
is always null; no live/CurrentResearchContext or archive context is created.
No strategy, signal, wall-clock historical availability or backfill implied.
A later engine build can change the recomputation; report binds build and config.

Regression verifies no factor before local admission, correction identity,
resync gap, deterministic recomputation, agreement with existing offline
geometry on synthetic fixture, exact pin rejection and CLI network isolation.

Replay report v2 adds a separate pine_replay diagnostic for the recorded
sequence. research.mode() == recorded_geometry, chan.replay_direction(),
wave.replay_direction(), fusion.replay_relation(). Only one last-bar
indicator evaluation; history indexing, strategies, nested contexts,
mixed research modes, wrong ticker/bar and ordinary live runs cannot
access these builtins. No geometry/empty bars means null diagnostic.
No historical per-bar Pine series or signal reconstruction.

## Offline replay workspace

Run from work/: `go run . --v3-replay-workspace -journal replay.json -sha256 VERIFIED_DIGEST`.
Optional -sequence (default 1, 0 final) and the same geometry parameters
as replay CLI. The entire pinned transcript is validated before opening;
one immutable in-memory byte slice is retained, no file following or live
network/token. Logical sequence navigation (first/previous/next/last and
integer jump), observed UTC, generation, pending revisions, gap status,
K-line pagination and Chan/Wave layers. Each selection recomputes the
selected frame and directly preceding logical frame, with same build/config.
Comparison checks exact analytical input, factor record, basis and structure
changes; no cross-basis price difference, no comparison across resync or
snapshot replacement. No geometry shown at a gap or unavailable projection.
One bounded worker at a time, clear on selection/error/stop; late results
rejected after cancellation/close. No auto playback or historical signal.
UI labels initially English. No desktop GUI execution claimed by CI.

Additional tests verify immutable input after opening the workspace, wrong
journal pin, timeline suffix validation, navigation, and failed load clearing.
