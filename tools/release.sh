#!/usr/bin/env bash
set -euo pipefail

REPO="One-Piecs/OpenBar"
DEFAULT_KEY_FILE="$HOME/Library/Application Support/mygo/update-keys/OpenBar-fork/mygo-update.key"

BASE_REF="main"
TIMESTAMP="$(date '+%Y%m%d%H%M')"
VERSION_OVERRIDE=""
DRY_RUN=false
WATCH=false
ALLOW_DIRTY=false

LOCAL=false
BUILD_ONLY=false
PUBLISH=false
SKIP_TESTS=false
KEY_FILE="$DEFAULT_KEY_FILE"

usage() {
  cat <<'EOF'
Usage: tools/release.sh [options]

Default mode triggers a GitHub Actions release build (.github/workflows/release.yml)
without building binaries locally: computes <upstream-version>.<YYYYMMDDHHMM>,
updates work/mygo.json and CHANGELOG.fork.md, commits, tags v<version>, and pushes.

Local mode (--local or --build-only) builds and packages signed macOS (darwin/arm64)
and Windows (windows/amd64) artifacts on this machine (produces .dmg on macOS or .zip
on Linux, plus Ed25519 update archives, manifests, and deltas).

Options:
  --base-ref <ref>           Upstream git ref used to read base version (default: main)
  --timestamp <YYYYMMDDHHMM> Timestamp suffix for version (default: current local YYYYMMDDHHMM)
  --version <version>        Explicit version override (default: <base>.<timestamp>)
  --dry-run                  Validate version, notes (and signing key in --local) without changes
  --watch                    Wait for the triggered GitHub Actions run (cloud mode)
  --allow-dirty              Allow uncommitted changes on tracked files
  --local                    Build, package, and upload locally instead of GitHub Actions
  --build-only               Implies --local; build & package to outputs/ without git/GitHub changes
  --publish                  With --local, publish GitHub Release as Latest (default: draft)
  --skip-tests               With --local, skip `go test ./...`
  --key <path>               With --local, path to mygo-update.key (default: ~/Library/Application Support/mygo/update-keys/OpenBar-fork/mygo-update.key)
  -h, --help                 Show this help message
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --base-ref)
      BASE_REF="${2:?missing value for --base-ref}"
      shift 2
      ;;
    --timestamp)
      TIMESTAMP="${2:?missing value for --timestamp}"
      shift 2
      ;;
    --version)
      VERSION_OVERRIDE="${2:?missing value for --version}"
      shift 2
      ;;
    --dry-run)
      DRY_RUN=true
      shift
      ;;
    --watch)
      WATCH=true
      shift
      ;;
    --allow-dirty)
      ALLOW_DIRTY=true
      shift
      ;;
    --local)
      LOCAL=true
      shift
      ;;
    --build-only)
      LOCAL=true
      BUILD_ONLY=true
      shift
      ;;
    --publish)
      PUBLISH=true
      shift
      ;;
    --skip-tests)
      SKIP_TESTS=true
      shift
      ;;
    --key)
      KEY_FILE="${2:?missing value for --key}"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

ROOT_DIR="$(git rev-parse --show-toplevel)"
cd "$ROOT_DIR"

BRANCH="$(git branch --show-current)"
if [ "$DRY_RUN" = false ] && [ "$BUILD_ONLY" = false ] && [ -z "$BRANCH" ]; then
  echo "Error: detached HEAD is not supported when tagging/pushing a release." >&2
  exit 1
fi

BASE_VERSION="$(
  git show "${BASE_REF}:work/mygo.json" | python3 -c '
import json, sys
data = json.load(sys.stdin)
v = str(data.get("version", "")).strip()
if not v:
    raise SystemExit("empty version in base ref work/mygo.json")
print(v)
'
)"
VERSION="${VERSION_OVERRIDE:-${BASE_VERSION}.${TIMESTAMP}}"
TAG="v${VERSION}"

echo "==> Target repository : ${REPO}"
echo "==> Mode              : $(if [ "$BUILD_ONLY" = true ]; then echo "local (--build-only)"; elif [ "$LOCAL" = true ]; then echo "local release"; else echo "cloud (GitHub Actions)"; fi)"
echo "==> Branch            : ${BRANCH:-<detached>}"
echo "==> Base ref / version: ${BASE_REF} (${BASE_VERSION})"
echo "==> Release version   : ${VERSION} (tag: ${TAG})"

if [ "$BUILD_ONLY" = false ] && [ "$ALLOW_DIRTY" = false ]; then
  if ! git diff --quiet || ! git diff --cached --quiet; then
    echo "Error: tracked working tree has uncommitted changes. Commit or stash first, or pass --allow-dirty." >&2
    exit 1
  fi
fi

if [ "$BUILD_ONLY" = false ]; then
  if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null; then
    echo "Error: local tag ${TAG} already exists." >&2
    exit 1
  fi
  if [ "$DRY_RUN" = false ]; then
    if [ -n "$(git ls-remote --tags origin "refs/tags/${TAG}")" ]; then
      echo "Error: remote tag ${TAG} already exists on origin." >&2
      exit 1
    fi
    if { [ "$LOCAL" = true ] || [ "$WATCH" = true ]; } && { ! command -v gh >/dev/null 2>&1 || ! gh auth status >/dev/null 2>&1; }; then
      echo "Error: GitHub CLI (gh) is missing or not authenticated." >&2
      exit 1
    fi
  fi
fi

SIGNING_KEY=""
if [ "$LOCAL" = true ]; then
  if [ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
    SIGNING_KEY="$MYGO_UPDATER_PRIVATE_KEY"
  elif [ -r "$KEY_FILE" ]; then
    SIGNING_KEY="$(<"$KEY_FILE")"
  else
    echo "Error: signing key not found. Set MYGO_UPDATER_PRIVATE_KEY or ensure ${KEY_FILE} exists." >&2
    exit 1
  fi
  if [ -z "$SIGNING_KEY" ]; then
    echo "Error: signing key is empty." >&2
    exit 1
  fi
  if [ -z "${GH_TOKEN:-}" ] && command -v gh >/dev/null 2>&1; then
    token="$(gh auth token 2>/dev/null || true)"
    if [ -n "$token" ]; then
      export GH_TOKEN="$token"
    fi
    unset token
  fi
fi

# Validate CHANGELOG.fork.md has either "## <version>" or a non-empty "## 未发布" section.
python3 - "$ROOT_DIR/CHANGELOG.fork.md" "$VERSION" <<'PY'
import pathlib, sys

changelog_path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
lines = changelog_path.read_text(encoding="utf-8").replace("\r\n", "\n").split("\n")

def heading_token(rest: str) -> str:
    fields = rest.split()
    if not fields:
        return ""
    tok = fields[0]
    if tok.startswith("[") and "]" in tok:
        tok = tok[1:tok.index("]")]
    return tok.removeprefix("v")

target_idx = None
unreleased_idx = None
for i, line in enumerate(lines):
    if not line.startswith("## "):
        continue
    rest = line[3:].strip()
    if heading_token(rest) == version:
        target_idx = i
        break
    if unreleased_idx is None and rest.startswith("未发布"):
        unreleased_idx = i

idx = target_idx if target_idx is not None else unreleased_idx
if idx is None:
    raise SystemExit(f"CHANGELOG.fork.md has neither '## {version}' nor '## 未发布' section.")

notes_lines = []
for line in lines[idx + 1:]:
    if line.startswith("## "):
        break
    notes_lines.append(line)

if not "\n".join(notes_lines).strip():
    raise SystemExit(f"Release notes in CHANGELOG.fork.md under '{lines[idx]}' are empty.")
PY

if [ "$DRY_RUN" = true ]; then
  if [ "$LOCAL" = true ]; then
    echo "==> Dry run OK (local mode): ready to build locally, update work/mygo.json + CHANGELOG.fork.md, tag ${TAG}, and upload."
  else
    echo "==> Dry run OK: ready to update work/mygo.json + CHANGELOG.fork.md, tag ${TAG}, and push to trigger GitHub Actions."
  fi
  exit 0
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/openbar-release-XXXXXX")"
NOTES_FILE="${TMP_DIR}/release-notes.md"
RESTORE_ON_EXIT=false

if [ "$BUILD_ONLY" = true ]; then
  cp "$ROOT_DIR/work/mygo.json" "${TMP_DIR}/mygo.json.orig"
  cp "$ROOT_DIR/CHANGELOG.fork.md" "${TMP_DIR}/CHANGELOG.fork.md.orig"
  RESTORE_ON_EXIT=true
fi

cleanup() {
  rm -f "$ROOT_DIR/work/resources/windows-amd64/Candle.exe"
  rmdir "$ROOT_DIR/work/resources/windows-amd64" 2>/dev/null || true
  rmdir "$ROOT_DIR/work/resources" 2>/dev/null || true
  if [ "$RESTORE_ON_EXIT" = true ]; then
    [ -f "${TMP_DIR}/mygo.json.orig" ] && cp "${TMP_DIR}/mygo.json.orig" "$ROOT_DIR/work/mygo.json"
    [ -f "${TMP_DIR}/CHANGELOG.fork.md.orig" ] && cp "${TMP_DIR}/CHANGELOG.fork.md.orig" "$ROOT_DIR/CHANGELOG.fork.md"
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

python3 - "$ROOT_DIR/work/mygo.json" "$VERSION" <<'PY'
import json, pathlib, sys
path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
data = json.loads(path.read_text(encoding="utf-8"))
data["version"] = version
path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
PY

python3 - "$ROOT_DIR/CHANGELOG.fork.md" "$VERSION" "$BASE_VERSION" "$NOTES_FILE" <<'PY'
import pathlib, sys

changelog_path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
base_version = sys.argv[3]
notes_path = pathlib.Path(sys.argv[4])

lines = changelog_path.read_text(encoding="utf-8").replace("\r\n", "\n").split("\n")

def heading_token(rest: str) -> str:
    fields = rest.split()
    if not fields:
        return ""
    tok = fields[0]
    if tok.startswith("[") and "]" in tok:
        tok = tok[1:tok.index("]")]
    return tok.removeprefix("v")

target_idx = None
unreleased_idx = None
for i, line in enumerate(lines):
    if not line.startswith("## "):
        continue
    rest = line[3:].strip()
    if heading_token(rest) == version:
        target_idx = i
        break
    if unreleased_idx is None and rest.startswith("未发布"):
        unreleased_idx = i

if target_idx is None:
    if unreleased_idx is None:
        raise SystemExit(f"CHANGELOG.fork.md has neither '## {version}' nor '## 未发布' section.")
    lines[unreleased_idx] = f"## {version} (基于上游 v{base_version})"
    target_idx = unreleased_idx
    changelog_path.write_text("\n".join(lines), encoding="utf-8")

notes_lines = []
for line in lines[target_idx + 1:]:
    if line.startswith("## "):
        break
    notes_lines.append(line)

notes = "\n".join(notes_lines).strip()
if not notes:
    raise SystemExit(f"Release notes for {version} in CHANGELOG.fork.md are empty.")
notes_path.write_text(notes + "\n", encoding="utf-8")
PY

if [ "$LOCAL" = false ]; then
  echo "==> Committing ${TAG} metadata and pushing branch + tag..."
  git add work/mygo.json CHANGELOG.fork.md
  git commit -m "Release ${TAG}"
  git tag -a "${TAG}" -m "OpenBar ${TAG}"
  git push origin "${BRANCH}" "${TAG}"

  HEAD_SHA="$(git rev-parse HEAD)"
  echo "==> Pushed tag ${TAG}. GitHub Actions will test, build, sign, and publish the release:"
  echo "    https://github.com/${REPO}/actions"

  if [ "$WATCH" = true ]; then
    echo "==> Waiting for GitHub Actions run for ${TAG}..."
    RUN_ID=""
    for _ in $(seq 1 20); do
      RUN_ID="$(
        gh run list --repo "${REPO}" --commit "${HEAD_SHA}" --limit 10 --json databaseId,headSha,headBranch,workflowName | python3 -c '
import json, sys
sha, tag = sys.argv[1], sys.argv[2]
for item in json.load(sys.stdin):
    if item.get("headSha") == sha and item.get("headBranch") == tag and item.get("workflowName") == "Release":
        print(item["databaseId"])
        break
' "$HEAD_SHA" "$TAG"
      )"
      if [ -n "$RUN_ID" ]; then
        break
      fi
      sleep 3
    done
    if [ -z "$RUN_ID" ]; then
      echo "Error: timed out waiting for GitHub Actions run for tag ${TAG}." >&2
      exit 1
    fi
    gh run watch "$RUN_ID" --repo "${REPO}" --exit-status
    gh release view "$TAG" --repo "${REPO}" --json url --jq .url
  fi
  exit 0
fi

# Local build & release path (--local or --build-only).
if [ "$SKIP_TESTS" = false ]; then
  echo "==> Running go test ./..."
  (cd "$ROOT_DIR/work" && go test ./...)
fi

echo "==> Building Windows candleshim..."
mkdir -p "$ROOT_DIR/work/resources/windows-amd64"
(cd "$ROOT_DIR/work" && GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o resources/windows-amd64/Candle.exe ./cmd/candleshim)

echo "==> Building verified signed Native macOS and Windows bundles..."
mkdir -p "$TMP_DIR/bin"
GOBIN="$TMP_DIR/bin" go install github.com/egoist/mygo/cmd/mygo@v0.11.1
MYGO_UPDATER_PRIVATE_KEY="$SIGNING_KEY" python3 tools/build-v3-native-desktop.py auto "$TMP_DIR/bin/mygo" "$TMP_DIR/native" --signed
mkdir -p "$ROOT_DIR/outputs"
for slug in darwin-arm64 windows-amd64; do
  rm -rf "$ROOT_DIR/outputs/$slug"
  mv "$TMP_DIR/native/$slug" "$ROOT_DIR/outputs/$slug"
done
cp "$TMP_DIR/native/native-package-manifest.json" "$ROOT_DIR/outputs/native-package-manifest.json"

rm -f "$ROOT_DIR/work/resources/windows-amd64/Candle.exe"
rmdir "$ROOT_DIR/work/resources/windows-amd64" 2>/dev/null || true
rmdir "$ROOT_DIR/work/resources" 2>/dev/null || true

DARWIN_DIR="$ROOT_DIR/outputs/darwin-arm64"
WIN_DIR="$ROOT_DIR/outputs/windows-amd64"
RELEASE_DIR="$ROOT_DIR/outputs/release"
rm -rf "$RELEASE_DIR"
mkdir -p "$RELEASE_DIR"

MACOS_PKG=""
DMG_SRC="${DARWIN_DIR}/openbar-${VERSION}-arm64.dmg"
if [ -f "$DMG_SRC" ]; then
  MACOS_PKG="${RELEASE_DIR}/OpenBar-v${VERSION}-macos-arm64.dmg"
  cp "$DMG_SRC" "$MACOS_PKG"
else
  MACOS_APP="${DARWIN_DIR}/OpenBar.app"
  if [ ! -d "$MACOS_APP" ]; then
    echo "Error: expected macOS bundle not found: ${MACOS_APP}" >&2
    exit 1
  fi
  MACOS_PKG="${RELEASE_DIR}/OpenBar-v${VERSION}-macos-arm64.zip"
  (cd "$DARWIN_DIR" && zip -qry --symlinks "$MACOS_PKG" OpenBar.app)
fi

WIN_EXE="${WIN_DIR}/OpenBar.exe"
if [ ! -f "$WIN_EXE" ]; then
  echo "Error: expected Windows executable not found: ${WIN_EXE}" >&2
  exit 1
fi

ZIP_STAGE="${TMP_DIR}/winzip"
mkdir -p "${ZIP_STAGE}/OpenBar"
cp "$WIN_EXE" "${ZIP_STAGE}/OpenBar/OpenBar.exe"
cp "$ROOT_DIR/LICENSE" "${ZIP_STAGE}/OpenBar/LICENSE"
cp -R "$ROOT_DIR/licenses" "${ZIP_STAGE}/OpenBar/licenses"
WIN_ZIP="${RELEASE_DIR}/OpenBar-v${VERSION}-windows-x64.zip"
(cd "$ZIP_STAGE" && zip -qr "$WIN_ZIP" OpenBar)

DARWIN_TAR="${DARWIN_DIR}/openbar-${VERSION}-darwin-arm64.tar.gz"
WIN_TAR="${WIN_DIR}/openbar-${VERSION}-windows-amd64.tar.gz"
DARWIN_MANIFEST="${DARWIN_DIR}/update-darwin-arm64.json"
WIN_MANIFEST="${WIN_DIR}/update-windows-amd64.json"

for req in "$DARWIN_TAR" "$WIN_TAR" "$DARWIN_MANIFEST" "$WIN_MANIFEST"; do
  if [ ! -f "$req" ]; then
    echo "Error: expected build output not found: ${req}" >&2
    exit 1
  fi
done

python3 - "$VERSION" "$REPO" "$TAG" "$DARWIN_MANIFEST" "$WIN_MANIFEST" <<'PY'
import json, pathlib, sys
version, repo, tag = sys.argv[1], sys.argv[2], sys.argv[3]
expected_prefix = f"https://github.com/{repo}/releases/download/{tag}/"
for mpath in sys.argv[4:]:
    data = json.loads(pathlib.Path(mpath).read_text(encoding="utf-8"))
    if data.get("version") != version:
        raise SystemExit(f"{mpath}: version={data.get('version')!r}, want {version!r}")
    if not str(data.get("notes", "")).strip():
        raise SystemExit(f"{mpath}: empty release notes")
    if not str(data.get("signature", "")).strip():
        raise SystemExit(f"{mpath}: missing signature")
    if int(data.get("size", 0)) <= 0:
        raise SystemExit(f"{mpath}: invalid size {data.get('size')!r}")
    if not str(data.get("url", "")).startswith(expected_prefix):
        raise SystemExit(f"{mpath}: url={data.get('url')!r} does not start with {expected_prefix!r}")
PY

ASSET_FILES=(
  "$MACOS_PKG"
  "$DARWIN_TAR"
  "$WIN_ZIP"
  "$WIN_EXE"
  "$WIN_TAR"
)
if [ -f "${DARWIN_DIR}/install.sh" ]; then
  ASSET_FILES+=("${DARWIN_DIR}/install.sh")
fi
for d in "${DARWIN_DIR}"/*.delta "${WIN_DIR}"/*.delta; do
  if [ -f "$d" ]; then
    ASSET_FILES+=("$d")
  fi
done
MANIFEST_FILES=("$DARWIN_MANIFEST" "$WIN_MANIFEST")

SHA_FILE="${RELEASE_DIR}/SHA256SUMS"
python3 - "$SHA_FILE" "${ASSET_FILES[@]}" <<'PY'
import hashlib, pathlib, sys
out = pathlib.Path(sys.argv[1])
rows = []
for p_str in sys.argv[2:]:
    p = pathlib.Path(p_str)
    h = hashlib.sha256(p.read_bytes()).hexdigest()
    rows.append((p.name, f"{h}  {p.name}\n"))
rows.sort(key=lambda item: item[0])
out.write_text("".join(line for _, line in rows), encoding="utf-8")
PY
ASSET_FILES+=("$SHA_FILE")

echo "==> Packaged release files (${#ASSET_FILES[@]} assets + ${#MANIFEST_FILES[@]} manifests):"
for f in "${ASSET_FILES[@]}" "${MANIFEST_FILES[@]}"; do
  echo "    - $(basename "$f")"
done

if [ "$BUILD_ONLY" = true ]; then
  echo "==> --build-only complete. Outputs in ${RELEASE_DIR} and platform folders."
  exit 0
fi

echo "==> Committing ${TAG} metadata and pushing branch + tag (local release)..."
git add work/mygo.json CHANGELOG.fork.md
git commit -m "Release ${TAG} [local-release]"
git tag -a "${TAG}" -m "OpenBar ${TAG}"
git push origin "${BRANCH}" "${TAG}"

echo "==> Creating draft GitHub Release ${TAG}..."
gh release create "${TAG}" --repo "${REPO}" --draft --verify-tag --title "OpenBar ${TAG}" --notes-file "${NOTES_FILE}"

echo "==> Uploading release binaries and installers..."
gh release upload "${TAG}" --repo "${REPO}" --clobber "${ASSET_FILES[@]}"

echo "==> Uploading signed update manifests..."
gh release upload "${TAG}" --repo "${REPO}" --clobber "${MANIFEST_FILES[@]}"

if [ "$PUBLISH" = true ]; then
  echo "==> Publishing GitHub Release ${TAG} as Latest..."
  gh release edit "${TAG}" --repo "${REPO}" --draft=false --latest
fi

URL="$(gh release view "${TAG}" --repo "${REPO}" --json url --jq .url)"
echo "==> Done! Release URL: ${URL}"
