# Unified V3 deployment preflight (development only)

The integration branch combines ef722017ad9cb09bd7d31b55816f0ff1d60f174f and b6b463e5a338a1f47c9d210e2818d41f4716d5e5.
Both deployment and historical wire gates pin Hub cf21d8f83628c395362dd764e1245e9078453908.

Run from work, with an owner-provided ordinary reader token in the environment:

    go run ./cmd/v3preflight

The probe calls /v3/deployment-capabilities, then (only after chart transport
admission) /v3/capabilities. Requires explicit persistent snapshots, mounted
registered factors, exact 31-day minute and 730-day native bounds, and selected
revision transport; the history contract must also advertise guarded sync and
local quota. Fail closed with no fallback or provider calls. The ordinary
chart startup path is unchanged. Provider_checked and data_ready remain false.
The test transcript includes live, raw-only persistent and actual SQLite
factor-registry-mounted modes; an empty mounted registry proves route
availability, not factor authority or symbol coverage.

Unified candidate artifact upload is enabled. The evidence tool requires the
explicit unified profile, all five run IDs (14 jobs), both exact Hub checkout
pins, and both unexpired artifact metadata records. Legacy receipts remain
distinct and cannot authorize the unified branch. Archive bytes, attempt
provenance, native macOS and real provider/desktop readiness remain separate.

    python3 tools/v3-candidate-evidence.py --profile unified --source SOURCE_SHA --hub HUB_SHA --ci-run CI_ID --wire-run WIRE_ID --hub-run HUB_ID --deployment-run PREFLIGHT_ID --installer-run INSTALLER_ID
Native macOS release validation is unchanged. No release or main update.
