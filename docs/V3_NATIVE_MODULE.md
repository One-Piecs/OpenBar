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

## P5.3 direct snapshot candidate

Pin updated to 404246c273e79a5d5474f432dd67d8da099b59ca for the Go checkout formatting fix.
NativeClient is compiled only under openbar_v3_native and hub_native_sdk,
borrows a started Engine, and reuses the HTTP client's snapshot assembly and
revision transition validation. It converts typed IDs into the existing
checkpoint cursor representation; explicit scope and cursor hash checks
prevent cross-dataset adoption. A synthetic multipage and correction fixture
and a real missing-authorization Engine exercise the candidate path.
The ordinary desktop chart route is unchanged. Sync, quote, factor,
application lifecycle and final module adoption are subsequent gates.

Formatting baseline 5725c51: the selected OpenBar toolchain formatted the
three affected Go sources and verified idempotence. The native compatibility
gate now checks them without modifying the checkout. The temporary formatting
workflow is removed and Go checkouts use LF on Windows as well.

P5.4/P5.5: direct Native sync planning and explicit synchronization use
shared request/receipt validation, checking actual immutable owner scope via
cache-only plan before mutation. Typed rate-limit errors preserve retry and
partial commit receipts. Direct quote pull/subscribe share existing quote
and event validation; cached permission, explicit refresh and probe map to
existing reports. Synthetic tests exercise scope rejection, partial receipts,
quote ordering and symbol rejection. No chart route switch or auto-fill.

P5.4/P5.5 format baseline 926abbc: eight modified Go sources formatted
and checked for idempotence with the selected Go toolchain. The one-shot
workflow is removed; the Native CI format check covers all these files.

P5.6 adds native factor receipts using the same canonical JSON and SHA256
pin as HTTP; shared rolling-minute/recovery algorithms; a bounded atomic
native revision drain; and ChartClient / MarketDataClient interfaces.
The ordinary chart session depends on ChartClient, but its factory still
selects HTTP. Native client Close is a borrowed-facade no-op, not an Engine
shutdown. No factor fallback or new data authority is claimed.

P5.6 format baseline 8728e96: seven affected Go sources were formatted
with the selected Go toolchain and checked for idempotence. The one-shot
workflow is removed, and the strict Native compatibility gate covers them.

P5.7 explicit desktop entry: --v3-native-hub -data-dir ABS_PATH -scope SCOPE
[-client-id ID] [-factor-source SOURCE] -allow-retention -confirm-owner-stopped.
Requires the verified dual build tags, enabled V3 settings, and no external
Hub/LAN configuration. Reuses existing V3 cached OAuth authorization only;
no interactive OAuth, no auto-fallback. Startup deadline is separate from
Engine lifetime. The application holds one LocalOwner; chart leases do not
close it. Ordinary chart, quote display/watch and permission paths select
Native through the owner. Legacy transport-only provisional SSE is refused
in Native mode pending a direct equivalent. The normal desktop route and
research/CLI entries remain unchanged. Native compatibility CI additionally
builds the actual Windows desktop on Linux and runs Windows desktop tests.

P5.7 formatting baseline 4ae5d53: fifteen owner/desktop Go sources
formatted and checked. Full desktop CI exposed the P5.6 missing optional
FetchProvisional method; ChartClient now includes it and Native explicitly
revokes/declines this transport-only feature. No hidden HTTP fallback.
The strict format gate covers both corrected adapter files as well.

P5.8 ordinary desktop entry: verified Native builds now select the in-process
owner on normal startup when V3 is enabled and no explicit external URL or
legacy child mode is selected. The temporary --v3-native-hub entry is retired.
The device-local longbridge-native.json records only the client ID, explicit
retention consent and generated profile identity; the app config directory
owns hub-v3/<profile>. First startup does not enable history persistence.
Profile changes isolate new caches, not claim actual account identity.
Startup failure retains a fail-closed Native facade and leaves the GUI open.
The settings panel accepts existing cached OAuth client ID and retention
consent for next launch. Interactive OAuth, legacy cache migration and the
signed Native packaging pipeline are still separate gates; do not publish.

Startup formatting baseline 75e8f56: affected Go sources formatted using
the selected Go toolchain; the temporary write workflow is removed.
P5.8 packaging adds a read-only unsigned MyGo candidate gate. It prepares
the pinned Hub/SDK/protocol replacements in a temporary staged work tree,
checks the actual embedded binary build info and refuses external Hub
executables. The candidate generates Windows EXE and macOS app bundles on
Linux without a native macOS runner. Updater configuration is removed only
from unsigned staged candidates. Signed DMG, update manifests and release
pipeline adoption remain gated on OAuth and end-to-end startup acceptance.

Route transition guard: a verified desktop started with explicit V2/off
cannot fall through to localhost HTTP on a settings change to V3; the
Native route remains unavailable until normal restart. Changing client ID
or withdrawing retention closes the active owner immediately. A profile
switch never starts a second provider in the same session.

Transition guard gofmt baseline 7748dc2 passed. The first unsigned package
check falsely matched the existing licenses/github.com/One-Piecs/longbridge-hub
directory after validating the executable's build metadata. Only files and
symlinks are now checked for standalone Hub executable names. Final macOS
bundle and corrected package CI remain required.

Ordinary CI identified missing English translations for the desktop settings
panel. The local Native preference, restart and startup-failure messages now
have English mappings and the new Go file is included in the format gate.

Interactive Native authorization: pin updated to f4b9c8f5a97b4e7251686eab83d0ce3079bde5e0. The settings
login button initiates fresh public-client registration and PKCE browser
consent, not manual Client ID input. Existing owner admission is replaced
with an unavailable Native facade before drain and registration. Closing
the settings or application cancels authorization. On success, only the
new client ID is saved with a new local cache identity and retention off.
A normal application reopen applies the new profile; no launch flags.
Existing cached OAuth profiles remain readable; no legacy data migration or
provider revocation is claimed. Live-account testing and final signed
release are still pending.

OAuth format baseline 272ef97: seven affected Go files checked and
formatted with the selected Go toolchain (three files required changes).
The one-shot formatter workflow is removed; read-only CI enforces gofmt.

Credential/data separation candidate (3f0837982899a7168618a130f61a089706a9da6d): authenticated quote-profile
MemberId binds a stable local Profile and retention choice independently of
OAuth ClientID. Same-member reauthorization and switching back reuse the
original database directory and scope. Different members get separate profiles.
Startup enforces the expected member before opening history. Legacy unbound
profiles are preserved in the account index but never automatically adopted;
no file deletion or history migration occurs. Retention toggles preserve the
profile; disabling stops persistence. Member identity probe and refresh tests
are offline; actual cross-authorization identity stability remains a release
gate. A normal app reopen still applies the selected credential.

Account identity format baseline 0e6c672: eight affected Go sources checked
with the selected gofmt (three required changes). The one-shot formatter
workflow is removed; the Hub pin includes the formatting-only correction.

V2/V3 settings parity first gate: machine-local V3 URL/token/CA and embedded
enable are separate from V2 rollback fields. Shared enable/protocol rows and
settings drafts select an explicit external endpoint or the Native owner;
explicit environment URL remains a higher-priority compatibility override.
No automatic transport fallback or mixed credentials. Saving a route change
requires the old Native owner to drain. Starting a new Native owner from a
V2/external session requires normal reopen. V3 region remains international
only pending SDK support; remote TLS permissions remain read-only restricted.
Local logout detaches the active credential and preserves the account index,
cache and old token file; it does not revoke provider authorization. Tests
cover independent credentials, selection and reauthorization after logout.

Unified settings format baseline 1e454c0: ten affected Go files checked
using the selected Go toolchain; eight changed. The one-shot formatter
workflow is removed, and the Native compatibility gate covers them.

Hot-start gate: committed settings and successful OAuth can launch a new
Native Engine in a bounded worker without reopening OpenBar. The UI adopts
one result, and abandoned workers close their unclaimed owners. Retention
changes restart the owner using its original profile. Old V2 embedded
admission is explicitly disabled before Native startup, including stale
resolver snapshots; failed V2 drain is sticky until exit. The legacy UI
regression test now edits drafts, confirms them and tests actual HTTP
metadata rather than mutating live settings. Regional support remains a
separate SDK gate. No release or live-account claim.

Hot-start gofmt baseline 4cdb74d: ten affected Go files checked, eight
changed, formatter CI passed. Remove the one-shot workflow. Final guards
prevent queued OAuth completions from restarting Native during shutdown and
ensure legacy V2 restart never ignores a failed drain. Final strict format
and desktop CI remain mandatory.

V3 settings visibility regression: OAuth and permission actions are rendered
from requested configuration, not the existence of a running Owner or a
clean draft. Pending edits remain explicit; no query uses an uncommitted
route. A stock build displays the missing embedded capability instead of
hiding login. Initial authorization can create a fail-closed facade after
legacy admission is disabled even when no Native Owner exists. The UI test
covers nil Owner, failed startup and dirty draft in both desktop builds.

Settings visibility format baseline f8e9924: six affected Go files checked
with the selected toolchain, one changed, and formatter idempotence passed.
The one-shot formatter workflow is removed; ordinary Native CI enforces
formatting and the actual desktop UI regression.

Release correction: GitHub Release uses the same verified Native builder as
unsigned candidates, with updater signing enabled. The final binaries and
full update payloads must match, and macOS release validation runs patched
Native tests. Linux retains the existing App/zip fallback. V2 action rows
remain visible during protocol drafts, but clicks require committed config.
Local release CLI now uses the same builder, fetches the pinned Hub automatically, and refuses uploads without a matching signed Native manifest and verified full update payloads.

Release correction format baseline b051856: three modified Go files
are gofmt clean; release CLI compiles and both Python build/verification
scripts pass syntax compilation. Remove temporary formatting workflow.
Signed publishing and native installation acceptance are still pending.

Local shell packaging bypass fix: build-local.sh and release.sh --local /
--build-only now call the verified Native builder, as does the former
ci-build-platforms.sh compatibility entry. Existing platform folders are
replaced only after successful builds and verification. --skip-dmg is
preserved; local macOS may generate DMG, Linux creates App/ZIP. Candidate
CI checks all desktop packaging entry points and records the source commit
in the artifact manifest. This does not republish any old release.

Desktop chart usability correction: a live Native status distinguishes
missing authorization, disabled history and unavailable owner. Explicit
member-bound history retention enables bounded chart auto-sync without
environment flags, with a rolling five-minute local attempt window; provider
budget and scope checks still apply. Native default daily charts are clearly
unadjusted, separate from the explicit forward-factor path (no fallback
on factor errors). Weekly/monthly and live provisional support remain
separate limitations. Login can apply only the source draft; permission
row is compact and reports the failure category. Live-account chart
acceptance and signed packaging remain required.

The desktop default StocksETH=true otherwise requests an all-session
snapshot that the regular-session sync contract cannot populate. Native
charts now explicitly select regular-session history, preserve the global
preference for other routes, and label the limitation in settings and
source status. No extended-session history support is claimed. Initial
format baseline 445fa5c passed; the remaining edits require final CI.

Desktop degradation and switching: ordinary GUI chart routes have V2-style
Yahoo / Eastmoney backup. An initial or revision failure replaces the whole
series on successful backup seed; paging and streaming remain pinned to the
adopted feed until reopen. Strict V3 clients remain fail-closed. Backup
watchlist data and native quote pulls are separately owned display caches;
provider quote wins when fresh. Native active-symbol subscriptions and
bounded watchlist pulls no longer need experimental environment flags.
Distinct datasets can use successive sync slots without a global one-minute
cooldown; existing attempt caps and Engine quotas remain. No backup data
is written to the Hub and no fallback alert/trade price is enabled.
Live Native candle production remains a separate task.

First desktop fallback formatting baseline ec0d10c passed. Follow-up
aligns Native attempt windows with the Engine's 30-second quota while
retaining a per-dataset 60-second cooldown. Status and watchlist tooltips
label backup feeds, not Native live bars. Added full chart adoption fixture
from unavailable Native Owner to independent history/stream. Final format
and CI required.

Final fallback format baseline 6bb1cf6: formatter checked all changed Go
sources, including view.go; the one-shot workflow is removed. Initial
ordinary CI and package candidate passed; final regression remains required.

Native minute reconciliation: ordinary retained raw-minute charts call the
pinned Hub RefreshMinute API once per minute, under the same desktop gate
and persistent Engine quota. The 30-second cache/revision poll remains;
Native raw chart workers no longer stop after 120 local reads. Closed or
unknown calendar dates skip upstream work. No quote-to-OHLCV synthesis or
native candle push is claimed. The bundled calendar covers 2026 only and
requires maintenance. Quiet Native quote sessions and temporary capacity
failures can renew within existing bounded stream policies. Live provider
acceptance remains outstanding.

Corrective desktop session routing: preserve ETH intent instead of forcing
regular snapshots. Ordinary Native US intraday ETH charts now select the
existing backup chart path before touching the Native cache. During weekday
US regular hours a minute cache older than three minutes is not sufficient
for an ordinary live chart and triggers whole-series fallback; the freshness
heuristic is not calendar certification. Active ETH fallback price uses a
fresh actual chart candle close, labelled as such, instead of the daily
spark quote. Other securities retain their independently sourced quotes.
This is mitigation, not completion of Native ETH or trade-driven candles.

Ordinary Native desktop charts now use nonpersistent provider forward-adjusted
candles with explicit ETH/RTH, independently of the history-retention switch.
The initial series, 15-second provider polling, paging and gap repair use
the same Native owner. Failure transfers the entire chart to Yahoo/Eastmoney;
strict snapshot/research routes remain unchanged. This is polling, not
trade-driven realtime. Unsupported custom intervals may use the backup.
