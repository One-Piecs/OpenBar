# V3 migration and release candidate

Status: development candidate with V3 cache-first listed-stock chart routing
by default; explicit V2 rollback remains. Research modes remain opt-in.
Candidate validation is not permission to publish, change the updater or
activate a provider integration. Existing published versions are unchanged.

## Version pairing

- Ordinary application: V3 cache-first routing for supported listed stocks.
  Embedded longbridge-hub/v2 v2.3.4 remains available via the explicit HubV2
  setting. No implicit fallback when V3 fails.
- V3 consumer: explicit local HTTP Hub service, default 127.0.0.1:44131,
  separate LB_HUB_TOKEN. Do not copy the V2 settings token/URL automatically.
- Tested wire producer: One-Piecs/longbridge-hub commit
  ebbd1f89b9ce9360b59e12730cd814dc45bafc59, branch feat/v3-factor-export.
  This is a pinned development revision, not a released SDK module.
  Earlier v3 commit 942c24d2cd594e7ce4aa6d3a8d979aa840b91b91 implements
  raw snapshot/revisions but not the factor service; a trusted pinned
  local factor file is still supported.
- Hub factor service is opt-in and needs actual owner-registered factor
  evidence. No authoritative factor acquisition has been established;
  see Hub docs/V3_FACTOR_AUTHORITY_AUDIT.md.

## Non-destructive upgrade and rollback

No V2 settings.json or cache rewrite/migration is required. No credentials
are copied into V3 settings. Normal launch selects V3 by default for listed
stocks, so validate the V3 service before switching binaries. Explicit
research/doctor/sync modes use a first-argument selector; the reserved
research prefix remains fail-closed. Never reuse a V2 data directory for
V3 research state. Checkpoint default path is OS user config directory /
OpenBar/v3-checkpoints / dataset-range digest. Journal uses an explicitly
chosen existing private directory. Do not mix checkpoint and journal.

Before updating, stop all cooperating writers. Preserve the exact existing
files and independently recorded digest, securely, in a separate private
backup. Retain the older executable and its compatible Hub revision.
Do not delete the v3-owner.lock inode while a process may hold it. The
lock file may remain after a clean exit. Do not use old builds that ignore
the lease concurrently with new builds. Direct library users must acquire
their own owner lease.

Checkpoint v1 and Journal v1 have unchanged envelope formats. Current
reader validates checksum, dataset/range, cursor and typed payload.
Unknown versions/corruption fail closed, not silently reset. Native preview
report v2, replay report v2 are distinct report schemas, not persistence
formats. Replay accepts exact independently pinned exported journal bytes.
Do not import an analysis report as a checkpoint or reconstruct historical
availability from today's latest snapshot.

Rollback: close current writers; run the previous executable with its
matching configuration, select the explicit Hub V2 setting if V3 is unavailable.
Retain V3 data untouched; if an older version is incompatible, use a
separate directory or restore a verified compatible backup into a separate
directory with all writers stopped. Never downgrade unknown formats in
place, overwrite the sole evidence copy, or silently substitute factors.
This is a procedure, not a backup/migration tool.

## Candidate verification (no live provider)

1. Exact candidate SHA, pinned Hub producer SHA, clean build.
2. Linux core/vet/race, Windows full test/UI, Cross-compile & Tools.
3. Linux and Windows V3 wire gate using actual Hub SQLite/HTTP handler
   bytes and Store/Journal consumer.
4. Windows native executable smoke: exact V3 entry help and unknown
   research mode rejection, without credentials or ordinary GUI startup.
5. Owner lock contention, pre/post rename process exit, filesystem
   faults, malformed protocol, exact journal replay and gap handling.
6. Development CI does not allocate macOS native runners; cross-compilation
   is not macOS runtime verification. Formal OpenBar Release requires the
   native macOS gate; Hub release preflight dispatch uses
   release_validation=true on the exact release candidate.
7. No tag, version bump, release signing, updater change or publication
   is performed by candidate tests.

Operational readiness still needs owner-provided authorized factor evidence,
actual local Hub compatibility and data scope, and a real desktop run.
Power-loss durability, indefinite recording, production memory/latency SLA,
and historical trading signal availability are not established.

The persistence compatibility gate constructs the prior v1 envelopes and
verifies read/resume, including read-only journal inspection without a lock
file. Unknown versions (0, 2, 99) with otherwise valid checksums are refused,
even with explicit snapshot replacement; bytes remain unchanged and no
market request occurs. This checks the supported v1 envelope, not every
possible old application build. Windows executable smoke uses a native
console build, not the packaged GUI installer or legacy Candle.exe shim.

## Unsigned candidate build artifact

The existing Linux cross-compile job retains raw Windows amd64 and Darwin
arm64 executables and, only on pushes to feat/v3-research-feed, uploads an
unsigned CI artifact named openbar-v3-unsigned-<exact commit>. It includes
manifest.json with source revision, pinned Hub wire producer, embedded V2
module version, Go build metadata, file sizes and SHA-256. It verifies the
embedded revision against the clean CI checkout. Artifact retention is 14
days. This is a build-only artifact, not an installer, signed app, update
manifest or proof that all other CI jobs passed. Do not distribute as a
production release. No release signing secret is read. The Windows native
entry smoke runs with a temporary profile and a 20s per-process deadline.

At the 63fd880 baseline, comparison with main found divergence (141 commits
ahead, 53 behind; merge base 8cc9213b40aeb30d61c01a9ce32ad764fa49c40d).
That historical comparison was superseded by merge e68cece28cf9260535d3d9612383d10a28a67cc2,
which includes upstream main 47ef8bf9297b6555b1ea34ddd0c1cf96f12134b0.
The later a92c357 candidate passed the prescribed matrix and is zero commits
behind that upstream revision. See V3_RC_ACCEPTANCE.md for the fixed evidence.
A passed matrix is not a production or signing authorization.

The candidate directory can be checked offline with tools/v3-candidate-verify.py
and independently trusted --source and --hub pins. It requires exactly the
two raw executables and manifest, checks schema, unsigned/build-only status,
embedded build metadata in the manifest, sizes and file digests. It does not
execute binaries or authenticate an unsigned manifest. Independently verify
the GitHub archive digest before extracting into an empty trusted directory.

## Deployment and rollback checklist

1. Keep V2 running on its existing port and directory. Use a distinct V3
   directory (LB_HUB_DATA) and loopback port 44131; do not point V3 at V2
   database files or reuse V2 credentials automatically. Stop cooperating
   V3 writers before backing up market.db, factors.db and associated SQLite
   files as one consistent private backup. Keep the owner lock file intact.
2. Check the exact OpenBar and Hub build provenance against the candidate
   manifest and wire contract, not just the version display. The prior
   v3.0.0-alpha.1 release is not a substitute for the current producer pin.
3. Use owner-authorized raw cache evidence and a trusted FactorSet source.
   Start cache-only first if appropriate; enable live persistent history
   only with explicit retention consent, owner scope and request budgets.
   Never assume provider entitlement from a local capability response.
4. Supply the ordinary reader LB_HUB_TOKEN and OPENBAR_V3_HUB_URL to
   OpenBar; check --v3-doctor, then --v3-doctor -symbol US:AAPL -interval 1m.
   A chart_cache_readable result is local projection readiness only, not
   freshness, completeness or a real-time data guarantee.
5. Test representative native daily, intraday and ETH data only where
   corresponding exact factor records and raw data actually exist. Leave
   auto-sync, gap-sync, quote pulls/SSE and factor roll opt-ins disabled
   initially. Enable each separately after validating its scope and budget.
6. Optional online factor import is live-Hub owner administration only.
   Keep LB_HUB_FACTOR_ADMIN_TOKEN distinct and outside OpenBar's environment;
   use the authorized importer with -hub and independent source digest.
   No automatic acquisition or inferred factor fallback is supported.
7. On failure select Hub V2 explicitly, retain the V3 files and evidence,
   and use the previous paired executables/configuration. Do not attempt an
   in-place schema downgrade or cross-scope restore. Do not share directories
   between processes or delete the owner lock to force access.
8. Before any formal publication, require Linux/Windows/wire/cross-compile
   gates on exact source plus native macOS release validation. Live provider
   acceptance, authority acquisition and a real desktop run remain separate
   owner prerequisites. This checklist has not been executed on a real deployment.

## Read-only candidate evidence collection

Use the authenticated GitHub CLI (gh) with read access, from a trusted checkout:

```sh
python3 tools/v3-candidate-evidence.py \
  --source OPENBAR_EXACT_SHA --hub HUB_EXACT_SHA \
  --ci-run OPENBAR_CI_RUN --wire-run OPENBAR_WIRE_RUN --hub-run HUB_CI_RUN
```

The collector reads the pinned producer checkout block at the exact OpenBar
revision, requires the successful development push runs and all ten named
required jobs (including their exact run attempts), and verifies the unique
unexpired unsigned artifact metadata. It refuses incomplete listings and
changed run attempts. It does not download or rehash the ZIP, attest the
artifact's build attempt, authorize publication, or establish live/provider
readiness. Compare the downloaded archive against the reported digest,
then verify the extracted manifest with v3-candidate-verify.py and separately
match its workflow_run_id and workflow_run_attempt to the CI receipt. Native
macOS validation remains a formal-release prerequisite only. The collector's
unit tests use local synthetic GitHub responses, no network or credentials.

## Deployment identity and elapsed-age preflight

Optionally set OPENBAR_V3_EXPECTED_SCOPE to the independently configured owner
scope. Ordinary V3 chart reads then reject a different dataset scope before
loading snapshot rows, without printing the scope. Existing unpinned owner
configuration remains backward compatible. A read-only Doctor check can also
require an independently pinned exact factor record SHA-256 and a maximum
elapsed age of the last displayed bar's open timestamp. Example:

```sh
OpenBar --v3-doctor -symbol US:AAPL -interval 1m \
  -expect-scope "$DATA_SCOPE" -expect-factor-sha256 "$FACTOR_SHA256" \
  -max-bar-age-seconds 86400
```

The optional age check is wall-clock elapsed time, not trading-calendar
freshness: weekends, closures, long-period bars and sparse instruments can
fail it legitimately. Omit the age gate when no independent acceptance
threshold exists. No provider request, factor substitution, or implicit V2
fallback is performed. See V3_FUNCTIONAL_PARITY.md for remaining differences.
