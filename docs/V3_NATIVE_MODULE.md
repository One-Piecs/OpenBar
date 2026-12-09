# P5 Native Engine module integration (development candidate)

Candidate Hub commit: `3c64211be771507e2bb0a6df33d8f36bb382b3c2`. This pin is for an isolated
compatibility experiment, not the production route or final release pin.
The preceding P4 contract and formatting CI must pass before adoption.

The two Hub major versions can coexist in a Go module, but their transitive
Longbridge SDK and protocol imports cannot independently select versions.
Therefore verify the combined dependency graph before adding Native Engine
to the ordinary OpenBar build. The gate reuses the pinned Hub SDK builder,
including module checksum/patch-anchor checks and generated Go formatting.
It links V2 and V3 using a temporary module, tests V3 missing-cache startup
with the legacy HTTP port occupied, and runs existing OpenBar market package
regression tests under the patched SDK graph on Linux and Windows.
No real credentials, subprocess Hub, listener owned by Native, or
provider request is required by the fixture.

The tracked work/go.mod and work/go.sum remain unchanged. A passing gate
does not prove concurrent V2/V3 provider ownership is safe or that legacy
live-account behavior remains identical. Do not run both providers;
do not switch the default route or authorize fallback. The current
child-based packaging and legacy rollback remain unchanged until a later
explicit Native Adapter and lifecycle acceptance step.

Code format policy for new/modified Go files: run the repository's
selected Go toolchain gofmt before committing, then verify gofmt -l
is empty on those files. The Hub has a full tracked-source format gate.
