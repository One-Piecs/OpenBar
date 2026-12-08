# Explicit V3 deployment preflight (development only)

This branch is based on feat/v3-research-feed, not the released main.
It does not change the research branch's existing experimental default chart
route, main's release, provider/quote budgets, embedded V2, factor selection,
snapshot/revision loading, or chart UI.

Run in work with the owner-provided token already in the environment:

```sh
go run ./cmd/v3preflight
```

OPENBAR_V3_HUB_URL defaults to http://127.0.0.1:44131; only explicit HTTP
loopback IPs are allowed. OPENBAR_V3_REVISION_TRANSPORT=ws requires the WS
revision route instead of polling. LB_HUB_TOKEN is never printed. No UI,
OAuth, provider query, sync, new owner, retry, fallback or data mutation.
Exit 0 means the advertised chart transport requirements were met, not
factor authority, actual data readiness, permission or production approval.
Exit 1 means unavailable or incompatible. Both provider_checked and
data_ready remain false. Exit 2 is usage error.

The preflight recognizes the live Hub alpha lbh.capabilities.v1 contract.
Missing/malformed/mismatched contracts and unexpected production, permission,
coverage, confirmation or fallback assertions are rejected. A raw-only
persistent service is valid as a capability response but not sufficient for
the ordinary chart's forward adjustment. The proposed registered_factors
capability identifier must be agreed and advertised by the integrated Hub
only when an explicit factor source and registry are actually mounted.
The preflight is not yet inserted into ordinary chart startup; doing so
would reject existing synthetic fixtures and factor-export builds that lack
the live capability route. Offline cache capability negotiation also remains
unimplemented.

## Integration blocker

Hub feat/v3-isolated-deployment and feat/v3-factor-export diverged from v3.
The former implements deployment and capability negotiation; the latter
implements the registered factor route, explicit quote budgets and native
daily snapshots up to 730 days. Neither branch alone is the complete
deployment for the OpenBar research branch. Do not silently fall back to
raw adjustment, reuse legacy V2 defaults, or infer daily support from a
schema number. Before wiring the preflight into chart admission, reconcile
the branches, negotiate factor and daily-window capabilities, validate
the exact registered factor record and raw dataset, and rerun cross-repo
wire contracts. No release promotion.

CI pins the actual Hub live wrapper producer at
cce987b343dcb13096d91e368e46a11629b00a71 and tests both persistence modes
without provider/OAuth; both currently must reject forward chart admission.
It is an additional deployment contract, not a replacement of the existing
2eb57f452fb4d016246c801aced8126639b99144 factor/daily wire pin.
Linux runner only for this branch.
