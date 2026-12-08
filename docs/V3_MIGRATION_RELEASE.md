# V3 research migration and release candidate

Status: opt-in experimental research. This branch does not replace ordinary
OpenBar market routing or publish a release. Candidate validation is not
permission to create a tag, publish Latest, change the updater or deploy a
provider integration.

## Version pairing

- Ordinary application: existing embedded longbridge-hub/v2 v2.3.4,
  existing settings, source priority and adjustment rules unchanged.
- V3 consumer: explicit local HTTP Hub service, default 127.0.0.1:44131,
  separate LB_HUB_TOKEN. Do not copy the V2 settings token/URL automatically.
- Tested wire producer: One-Piecs/longbridge-hub commit
  4edf7754a960dd3a9ce13ab0cfce4938e574afc5, branch feat/v3-factor-export.
  This is a pinned development revision, not a released SDK module.
  Earlier v3 commit 942c24d2cd594e7ce4aa6d3a8d979aa840b91b91 implements
  raw snapshot/revisions but not the factor service; a trusted pinned
  local factor file is still supported.
- Hub factor service is opt-in and needs actual owner-registered factor
  evidence. No authoritative factor acquisition has been established;
  see Hub docs/V3_FACTOR_AUTHORITY_AUDIT.md.

## Non-destructive upgrade and rollback

No V2 settings.json or cache rewrite/migration is required. No credentials
are copied into V3 settings. Normal launch is unchanged. V3 launch requires
an exact first argument. A mistyped reserved research prefix is rejected
rather than starting the ordinary app. Never reuse a V2 data directory for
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
matching configuration, use ordinary V2 startup if V3 is unavailable.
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
6. Keep macOS runtime CI outside this project's current acceptance
   policy; cross-compilation is not macOS runtime verification.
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
