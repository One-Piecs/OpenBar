#!/usr/bin/env bash
set -euo pipefail

REPO="One-Piecs/OpenBar"
DEFAULT_KEY_FILE="$HOME/Library/Application Support/mygo/update-keys/OpenBar-fork/mygo-update.key"

PUBLISH=false
BUILD_ONLY=false
BASE_REF="main"
TIMESTAMP="$(date '+%Y%m%d%H%M')"
VERSION_OVERRIDE=""
KEY_FILE="$DEFAULT_KEY_FILE"
SKIP_TESTS=false
ALLOW_DIRTY=false

usage() {
  cat <<'EOF'
Usage: tools/release.sh [options]

Build signed macOS (darwin/arm64) and Windows (windows/amd64) OpenBar releases
using the version format <upstream-version>.<YYYYMMDDHHMM>, update
work/mygo.json and CHANGELOG.fork.md, tag, and upload to GitHub Releases.

Options:
  --publish                  Publish GitHub Release (default creates a draft)
  --build-only               Build and package locally without git commit/tag/push/upload
  --base-ref <ref>           Upstream git ref used to read base version (default: main)
  --timestamp <YYYYMMDDHHMM> Timestamp suffix for version (default: current local YYYYMMDDHHMM)
  --version <version>        Explicit version override (default: <base>.<timestamp>)
  --key <path>               Path to mygo-update.key (default: ~/Library/Application Support/mygo/update-keys/OpenBar-fork/mygo-update.key)
  --skip-tests               Skip `go test ./...`
  --allow-dirty              Allow dirty tracked working tree (for local testing)
  -h, --help                 Show this help message
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --publish)
      PUBLISH=true
      shift
      ;;
    --build-only)
      BUILD_ONLY=true
      shift
      ;;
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
    --key)
      KEY_FILE="${2:?missing value for --key}"
      shift 2
      ;;
    --skip-tests)
      SKIP_TESTS=true
      shift
      ;;
    --allow-dirty)
      ALLOW_DIRTY=true
      shift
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
if [ "$BUILD_ONLY" = false ] && [ -z "$BRANCH" ]; then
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
echo "==> Base ref / version: ${BASE_REF} (${BASE_VERSION})"
echo "==> Release version   : ${VERSION} (tag: ${TAG})"

if [ "$BUILD_ONLY" = false ]; then
  if [ "$ALLOW_DIRTY" = false ]; then
    if ! git diff --quiet || ! git diff --cached --quiet; then
      echo "Error: tracked working tree has uncommitted changes. Commit or stash first, or pass --allow-dirty." >&2
      exit 1
    fi
  fi
  if ! command -v gh >/dev/null 2>&1 || ! gh auth status >/dev/null 2>&1; then
    echo "Error: GitHub CLI (gh) is missing or not authenticated." >&2
    exit 1
  fi
  if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null; then
    echo "Error: local tag ${TAG} already exists." >&2
    exit 1
  fi
  if [ -n "$(git ls-remote --tags origin "refs/tags/${TAG}")" ]; then
    echo "Error: remote tag ${TAG} already exists on origin." >&2
    exit 1
  fi
fi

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

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/openbar-release-XXXXXX")"
NOTES_FILE="${TMP_DIR}/release-notes.md"

cleanup() {
  rm -f "$ROOT_DIR/work/resources/windows-amd64/Candle.exe"
  rmdir "$ROOT_DIR/work/resources/windows-amd64" 2>/dev/null || true
  rmdir "$ROOT_DIR/work/resources" 2>/dev/null || true
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

# 1. Bump work/mygo.json version.
python3 - "$ROOT_DIR/work/mygo.json" "$VERSION" <<'PY'
import json, pathlib, sys
path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
data = json.loads(path.read_text(encoding="utf-8"))
data["version"] = version
path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
PY

# 2. Stamp CHANGELOG.fork.md heading for this version (space after version so mygo's ReleaseNotes parses it)
#    and extract the section notes for GitHub Release creation.
python3 - "$ROOT_DIR/CHANGELOG.fork.md" "$VERSION" "$BASE_VERSION" "$NOTES_FILE" <<'PY'
import pathlib, sys

changelog_path = pathlib.Path(sys.argv[1])
version = sys.argv[2]
base_version = sys.argv[3]
notes_path = pathlib.Path(sys.argv[4])

raw = changelog_path.read_text(encoding="utf-8").replace("\r\n", "\n")
lines = raw.split("\n")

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

# 3. Verify tests before building binaries.
if [ "$SKIP_TESTS" = false ]; then
  echo "==> Running go test ./..."
  (cd "$ROOT_DIR/work" && go test ./...)
fi

# 4. Build Windows candleshim resource cleanly and invoke mygo build for darwin/arm64 & windows/amd64.
echo "==> Building Windows candleshim..."
mkdir -p "$ROOT_DIR/work/resources/windows-amd64"
(cd "$ROOT_DIR/work" && GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o resources/windows-amd64/Candle.exe ./cmd/candleshim)

echo "==> Building signed macOS (darwin/arm64) and Windows (windows/amd64) bundles..."
(
  cd "$ROOT_DIR/work"
  MYGO_UPDATER_PRIVATE_KEY="$SIGNING_KEY" \
    go run github.com/egoist/mygo/cmd/mygo@v0.9.0 build -skip-installer -platform darwin/arm64,windows/amd64
)

# Clean up temporary Windows resource immediately so git tree stays spotless.
rm -f "$ROOT_DIR/work/resources/windows-amd64/Candle.exe"
rmdir "$ROOT_DIR/work/resources/windows-amd64" 2>/dev/null || true
rmdir "$ROOT_DIR/work/resources" 2>/dev/null || true

# 5. Assemble release directory and validate update manifests.
DARWIN_DIR="$ROOT_DIR/outputs/darwin-arm64"
WIN_DIR="$ROOT_DIR/outputs/windows-amd64"
RELEASE_DIR="$ROOT_DIR/outputs/release"
rm -rf "$RELEASE_DIR"
mkdir -p "$RELEASE_DIR"

DMG_SRC="${DARWIN_DIR}/openbar-${VERSION}-arm64.dmg"
DMG_OUT="${RELEASE_DIR}/OpenBar-v${VERSION}-macos-arm64.dmg"
if [ ! -f "$DMG_SRC" ]; then
  echo "Error: expected DMG not found: ${DMG_SRC}" >&2
  exit 1
fi
cp "$DMG_SRC" "$DMG_OUT"

WIN_EXE="${WIN_DIR}/OpenBar.exe"
if [ ! -f "$WIN_EXE" ]; then
  echo "Error: expected Windows binary not found: ${WIN_EXE}" >&2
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

python3 - "$VERSION" "$REPO" "$DARWIN_MANIFEST" "$WIN_MANIFEST" <<'PY'
import json, pathlib, sys

version = sys.argv[1]
repo = sys.argv[2]
expected_prefix = f"https://github.com/{repo}/releases/download/v{version}/"

for mpath in sys.argv[3:]:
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
  "$DMG_OUT"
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

# 6. Commit release version bump + changelog, tag, and push.
echo "==> Committing ${TAG} metadata and pushing branch + tag..."
git add work/mygo.json CHANGELOG.fork.md
git commit -m "Release ${TAG}"
git tag -a "${TAG}" -m "OpenBar ${TAG}"
git push origin "${BRANCH}" "${TAG}"

# 7. Create draft GitHub Release, upload binaries/installers first, then update manifests last.
echo "==> Creating draft GitHub Release ${TAG}..."
gh release create "${TAG}" --repo "${REPO}" --draft --title "OpenBar ${TAG}" --notes-file "${NOTES_FILE}"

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
