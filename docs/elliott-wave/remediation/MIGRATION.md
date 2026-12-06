# Wave Remediation Migration Notes

## Analysis identity

The analysis algorithm identifier is now `wave-v3-causal-time-semantics`; the calendar rules identifier is `openbar-calendar-v2`. New analysis/cache identities must include both. Existing cached analyses should be treated as stale and recomputed rather than relabeled with the new identifiers.

The change corrects causal Auto scale selection and calendar-derived bar completion time. Historical snapshots or strategy results produced by earlier identifiers are not proven equivalent and should retain their original version metadata.

## Pine mode

Existing scripts without a WaveMode setting continue to use `Local` for compatibility. `wave.mode()` now reports the state source. `Full` mode requires precomputed per-bar `WaveStates` aligned to `WaveStateTimes`; missing or misaligned context returns unavailable wave values. This pass does not yet provide the application-side Full historical state producer.

## Preset persistence limitation

Legacy Elliott Wave indicator parameter arrays store values but not whether a value came from a preset or was explicitly edited. For a legacy Fine indicator with MinGap equal to the generic default 2, the loader now applies Fine's MinGap 1. A non-default value is treated as an explicit override. A user intending to explicitly override Fine to exactly 2 cannot be distinguished from the legacy default until persistence adds an explicit override marker; this remains open under R06.
