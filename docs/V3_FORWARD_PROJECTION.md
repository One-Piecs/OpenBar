# V3 current forward-adjusted projection (experimental)

SelectForward explicitly selects one trusted Hub adjustment.Record JSON
(with independent exact byte SHA-256) on an already admitted Store. No
automatic factor selection, registry access, provider call or corporate action
fetch. Owner is responsible for supplying the currently applicable registered
record and for establishing retention and factor authority. The exact pin is
not a signature or freshness proof. Maximum record 1 MiB and 4096 bands.
Only canonical US/HK regular raw 1m longbridge/date-v1 inputs are admitted.

The stdlib-only projection mirrors the relevant Hub adjustment contract at
942c24d2cd594e7ce4aa6d3a8d979aa840b91b91: canonical decimal normalization,
ordered contiguous positive bands, last factor 1, SHA-256 of normalized
FactorSet JSON with the forward-factor-v1 prefix, exact rational decimal
multiplication without rounding, 80-character price bound, raw provenance,
unchanged volume and timestamps, unknown derived finality. Factor registration
and observation receipt must not exceed the sampled current cutoff. Known
close boundaries may not cross factor bands; unknown boundaries remain
unknown (as in Hub), and caller must establish factor applies to the whole bar.
No assertion of coverage, historical availability or causal trading signal.

Projection identity includes raw epoch/generation, forward Basis, exact factor
record SHA-256 and exact raw dataset/range/rows digest. Cursor-only changes
outside the range do not change the input digest. Any factor selection,
including a failed selection, replaces/clears the previous selected identity.
PublishForwardIfCurrent validates both the selected projection and the current
raw generation under the same Store mutex; a changed basis or raw generation
rejects obsolete publication. Selection is in-memory only; reopen requires
successful consumption and explicit factor selection. No persistent derived
report or automatic analysis recalculation. Caller must bind engine config and
build, and explicitly invalidate already displayed results upon change/failure.
The ordinary raw PublishIfCurrent is not the forward projection publication API.

Tests include Hub fixture values, independently calculated canonical basis
golden, exact decimals, pointer ownership, registration cutoff, band failures,
scope/digest mismatch, basis replacement and raw generation invalidation.
The implementation is a deliberately restricted compatibility subset, not an
import of the Hub v3 module (OpenBar still depends on v2); cross-repository
parity beyond the pinned golden requires further differential testing.
No default feed/adjustment changes or new dependency. CI pending.
