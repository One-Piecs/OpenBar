# V3 research RC evidence — 2026-12-08

Fixed previously tested source: `a92c35748fe5cd7c240fc4d7f8d368d26a9db96a`.
Upstream: `47ef8bf9297b6555b1ea34ddd0c1cf96f12134b0` (v0.14.1).
Hub wire producer: `4edf7754a960dd3a9ce13ab0cfce4938e574afc5`.
Embedded V2: v2.3.4. Source was 148 commits ahead and zero behind upstream
at the recorded check.

| Gate | Evidence |
|---|---|
| Linux incl. race | [PASS](https://github.com/One-Piecs/OpenBar/actions/runs/48056492103/job/147444361390) |
| Windows unit/UI/entry smoke | [PASS](https://github.com/One-Piecs/OpenBar/actions/runs/48056492103/job/147444361427) |
| Cross-compile & Tools | [PASS](https://github.com/One-Piecs/OpenBar/actions/runs/48056492103/job/147444361220) |
| Wire Linux | [PASS](https://github.com/One-Piecs/OpenBar/actions/runs/48056492175/job/147443221900) |
| Wire Windows | [PASS](https://github.com/One-Piecs/OpenBar/actions/runs/48056492175/job/147443221681) |
| macOS runtime | excluded by project policy |

GitHub artifact ID 16165028212, [download (requires access)](https://github.com/One-Piecs/OpenBar/actions/runs/48056492103/artifacts/16165028212).
Size 41937267 bytes; expires 2026-12-22T12:11:01Z. GitHub-reported archive
SHA-256: `045f0f77390334e8fe49b7b849592da2dbb490ce2f756ae8f4178174256aa9a9`.
Archive digest is metadata reported by GitHub, not an independent rehash
or signature. These results are for the exact source above, not future HEADs.

Before extracting, compare the downloaded ZIP digest against the recorded
trusted value (e.g. sha256sum or Get-FileHash -Algorithm SHA256). Extract
into an empty trusted directory, then run from repository root:

```sh
python3 tools/v3-candidate-verify.py /path/to/extracted \
  --source a92c35748fe5cd7c240fc4d7f8d368d26a9db96a \
  --hub 4edf7754a960dd3a9ce13ab0cfce4938e574afc5
```

New verifier checks manifest and file contents without launching executables.
It is an integrity check, not code signing, independent attestation, or
proof of authentic build metadata. No claims of verification of the actual
downloaded archive in this record.

Remaining blockers for production: independently authorized factor record
and coverage, live local Hub/desktop verification, signed packaged build and
release authorization. No upstream/main merge into fork main, tag, version
bump or updater publication is authorized by this record. V3 remains opt-in.
