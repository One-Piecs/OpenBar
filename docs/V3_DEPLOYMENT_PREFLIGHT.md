# Unified V3 deployment preflight (development only)

The integration branch combines ef722017ad9cb09bd7d31b55816f0ff1d60f174f and b6b463e5a338a1f47c9d210e2818d41f4716d5e5.
Both deployment and historical wire gates pin Hub daff80628f4f61b9602b7e713722596e070140c3.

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

### Explicit local V3 child owner (development)

Stop and disable all V2/standalone V3 owners first, including on other
hosts sharing the account. Use an already installed standard V3 config;
authorize separately with the standalone owner stopped. This mode does not
create another config, adopt another database or launch OAuth. LAN settings
are refused. Select the exact pinned profile-enabled Hub binary and a trusted
SHA256 (from a trusted build, not an arbitrary manifest):

```sh
OpenBar --v3-local-hub -binary /absolute/longbridge-hub-v3 \\
  -sha256 TRUSTED_DIGEST -env-file /absolute/standard/hub.env \\
  -confirm-owner-stopped
```

The controller copies and verifies bytes before executing offline version,
then starts serve-child with a new pipe-only token. Readiness requires the
child token at fixed loopback 44131; no attachment to other servers, no
restart or V2 fallback. Parent exit closes the pipe; bounded graceful
shutdown escalates to termination if needed. Child uses the existing owner
lock and cache, not a fresh database. Explicit GUI session only; settings
cannot switch to V2 while the child is selected. Ordinary startup remains
external Hub mode. The ordinary candidate is unbundled; the separate bundled candidate is described below. No installer yet;
real OAuth and native lifecycle/crash testing remain release gates.

The separate unsigned `openbar-v3-bundled-<commit>` CI artifact embeds the
pinned V3 Hub payload inside each OpenBar desktop executable (no external
binary download at runtime). The builder verifies source/build identities,
actual embedded bytes and hashes; Windows offline --v3-bundle-info checks
its runtime payload. The normal candidate and formal release remain separate.

For a bundled candidate, the explicit invocation simplifies to:

```sh
OpenBar --v3-local-hub -env-file /absolute/standard/hub.env -confirm-owner-stopped
````
Use `OpenBar --v3-bundle-info` to check the embedded payload without launching
any service. Existing installed configuration, stopped/disabled competing
owners and authorization are still prerequisites. No automatic child startup.

### Native embedding refactor

The Hub live module now exposes an importable `live/runtime` package. The
child-controller experiment is frozen; its bundled candidate workflow is
manual-only. Normal external Hub and wire contracts remain the default.
The authorized native SDK factory and OpenBar integration are separate gates;
do not advertise native embedding as available yet. Hub live contract tests
moved from the module root to ./runtime.

The pinned native runtime candidate includes audited, checksum-pinned
OAuth and WS instance transport extensions (SDK v0.33.0 and Protocol
 go/v0.5.0). These are foundations for native embedding, not a production
native factory: reconnect cancellation, SDK shutdown and dependency
integration in the host remain required. OpenBar still uses external V3
by default. Verified Hub builds no longer auto-load .env on SDK import;
use managed hub.env or explicit exported environment variables.

### Architecture consolidation P1

Hub now has a single root Go module. The /live command and existing package
import paths remain compatible, as do the current wire fixtures and schemas.
Cross-repository fixtures still run in their existing package directories;
Go resolves the unified root go.mod. OpenBar's own dependency and native
owner selection are unchanged until the native Engine and SDK lifecycle
contracts are ready. No tracked Hub submodule replace is required.

### Architecture consolidation P2

Hub has extracted managed config parsing, provider transport/profile mapping,
entitlement state and refresh admission, HTTP server/permission adapters,
local diagnostics, and CLI dispatch into internal packages. Runtime remains
the assembly root and the old CLI and wire-fixture paths stay compatible.
OpenBar's external feed behavior is unchanged; Native Engine integration
remains gated on the transport-independent Engine and SDK lifecycle.

P2 provider/engine consolidation: Longbridge quote/history/calendar/OAuth
cache adapters now reside in the provider package. HTTP-independent history
resource ownership is in internal/engine; the existing HTTP adapter borrows
it. Typed quote/history/minute policies are in internal/config. Existing
wire fixtures and executable paths remain unchanged. Native owner startup,
SDK cancellation and the public Engine service interface remain gated.

### P3 shared Engine session

The pinned Hub assembles one transport-independent session for its market,
entitlement, history resources and workers. Existing HTTP deployment borrows
this session and reserves its listeners before upstream startup. The shared
QuoteService owns pull/probe/stream limits and drains calls before resource
release. No public authorized Native Engine or OpenBar native startup is
enabled yet; same-directory exclusion, history admission parity, cross-directory
owner coordination and SDK lifecycle must be addressed before activation.
