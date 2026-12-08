# Current V3 Fusion/Pine diagnostic (report v2)

V3 native reports now include descriptive Fusion comparison of the latest
Chan pen and latest pair of reconstructed Wave pivots, with independent
endpoints, no alignment, confirmation or trading signal. Missing Wave
geometry leaves comparison unavailable. The fixed Pine diagnostic uses a
separate CurrentResearchContext pinned to the projection identity and last
bar, with native/Pine equality checked before publication. New builtins:
research.mode() = current_geometry, chan.current_direction(),
wave.current_direction(), fusion.current_relation(). Without explicit
context, wrong last bar/ticker/period, multi-bar evaluation, strategy,
nested security, mixed archive/current context or nonzero history offset,
current values are unavailable/na. Machine reuse resets at research
context boundaries; security clears both contexts. No arbitrary user scripts
or historical signal backfill, and wave.mode remains unavailable. A context
alone cannot attest to freshness: publication remains controller-guarded.
Existing offline report schema and archive-only builtins are unchanged.
Synthetic Pine and actual native regression tests pending platform CI.
