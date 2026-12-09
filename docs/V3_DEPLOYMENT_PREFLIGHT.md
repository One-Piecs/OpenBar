# Unified V3 deployment preflight (development only)

The integration branch combines ef722017ad9cb09bd7d31b55816f0ff1d60f174f and b6b463e5a338a1f47c9d210e2818d41f4716d5e5.
Both deployment and historical wire gates pin Hub 2a4c9d3e5dd7307b1990cd4e8cc79c7427546e31.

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


## Optional private LAN chart transport

Hub retains the local HTTP owner listener. Enable its separate TLS LAN
listener using its documented private CIDR, independent LAN token and server
certificate. Configure OpenBar with:

```sh
export OPENBAR_V3_HUB_URL=https://192.168.4.5:44431
export OPENBAR_V3_LAN_CA_FILE=/absolute/path/trusted-ca.pem
export OPENBAR_V3_LAN_TOKEN=YOUR_INDEPENDENT_LAN_TOKEN
```

Use the actual Hub private IPv4 address in the certificate IP SAN. Explicit
CA trust is required; no insecure option, proxy, DNS endpoint, redirect or
HTTP fallback. LB_HUB_TOKEN stays local and is never used for remote HTTPS.
Ordinary chart reads, revision HTTP/WSS, quote and optional SSE use the
explicit TLS transport without widening the original loopback constructor.
Remote automatic sync is suppressed and the remote client refuses Sync
before any request. Manual sync and research CLI remain loopback-only.
Populate the Hub cache on the owner host. Existing data-scope, factor pin,
quota and live-session policies remain unchanged. No remote trade execution.
This is an opt-in development candidate, not a public Internet endpoint.

### Local owner market permission diagnostic

```sh
cd work
go run . --v3-doctor -permissions
```

Uses only the configured loopback Hub and existing LB_HUB_TOKEN. Reads
GET /health?permissions=1 once, even in auth_required mode; no capabilities,
quote/history calls, subscriptions, writes or automatic refresh. The report
includes cached quote level, package/market metadata, limits and observation
time if available. The normal Hub deployment artifact now includes the
verified SDK extension for full package details; direct developer go builds
and older stock binaries still omit these fields.
A reported profile is not proof of current individual-symbol access. This
option is mutually exclusive with other chart diagnostic flags (except -hub).
LAN requests are refused before any network call.

V3 settings > Data source > quote permissions: explicitly read the local
cached permission profile, or separately enter one canonical stock symbol
(e.g. AAPL.US, 700.HK, 600519.SH) and click Probe symbol. The probe uses
one shared Hub quote pull budget unit on its existing WS context. It does
not subscribe or request history and cannot establish real-time entitlement.
No requests are made merely by opening settings. LAN readers are refused.

After reading a snapshot from a Hub advertising refresh_supported, the
settings panel offers an explicit Refresh permissions button. It performs
one provider profile request, with the Hub enforcing a 60-second interval.
No automatic refresh or retry. Failed refresh keeps the previous displayed
snapshot. A new actual Hub handler transcript tests the read/refresh wire
contract on Linux and Windows without contacting Longbridge.
