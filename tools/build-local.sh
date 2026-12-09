#!/usr/bin/env bash
set -euo pipefail

DEFAULT_KEY_FILE="$HOME/Library/Application Support/mygo/update-keys/OpenBar-fork/mygo-update.key"

PLATFORMS="darwin/arm64,windows/amd64"
SKIP_DMG=false
RUN_TESTS=false
SIGN=false
KEY_FILE="$DEFAULT_KEY_FILE"

usage() {
  cat <<'EOF'
Usage: tools/build-local.sh [options]

Build and package OpenBar locally into outputs/ without modifying git state,
work/mygo.json, CHANGELOG.fork.md, or publishing to GitHub.

Options:
  --platform <list>   Comma-separated targets (default: darwin/arm64,windows/amd64)
  --skip-dmg          Pass -skip-dmg to mygo build and package OpenBar.app as .zip on macOS
  --test              Run `go test ./...` before building
  --sign              Sign update archives/manifests using MYGO_UPDATER_PRIVATE_KEY or --key
  --key <path>        Path to mygo-update.key (implies --sign)
  -h, --help          Show this help message
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --platform)
      PLATFORMS="${2:?missing value for --platform}"
      shift 2
      ;;
    --skip-dmg)
      SKIP_DMG=true
      shift
      ;;
    --test)
      RUN_TESTS=true
      shift
      ;;
    --sign)
      SIGN=true
      shift
      ;;
    --key)
      KEY_FILE="${2:?missing value for --key}"
      SIGN=true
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

VERSION="$(
  python3 - "$ROOT_DIR/work/mygo.json" <<'PY'
import json, pathlib, sys
data = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
v = str(data.get("version", "")).strip()
if not v:
    raise SystemExit("empty version in work/mygo.json")
print(v)
PY
)"

echo "==> Local build version: ${VERSION}"
echo "==> Target platforms   : ${PLATFORMS}"

SIGNING_KEY=""
if [ "$SIGN" = true ]; then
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

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/openbar-local-build-XXXXXX")"
cleanup() {
  rm -f "$ROOT_DIR/work/resources/windows-amd64/Candle.exe"
  rmdir "$ROOT_DIR/work/resources/windows-amd64" 2>/dev/null || true
  rmdir "$ROOT_DIR/work/resources" 2>/dev/null || true
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

if [ "$RUN_TESTS" = true ]; then
  echo "==> Running go test ./..."
  (cd "$ROOT_DIR/work" && go test ./...)
fi

has_platform() {
  case ",${PLATFORMS}," in
    *,"$1",*) return 0 ;;
    *) return 1 ;;
  esac
}

if has_platform "windows/amd64"; then
  echo "==> Building Windows candleshim..."
  mkdir -p "$ROOT_DIR/work/resources/windows-amd64"
  (cd "$ROOT_DIR/work" && GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o resources/windows-amd64/Candle.exe ./cmd/candleshim)
fi

echo "==> Building verified Native desktop packages..."
mkdir -p "$TMP_DIR/bin"
GOBIN="$TMP_DIR/bin" go install github.com/egoist/mygo/cmd/mygo@v0.11.1
NATIVE_ARGS=(auto "$TMP_DIR/bin/mygo" "$TMP_DIR/native" --platform "$PLATFORMS")
if [ "$SIGN" = true ]; then
  NATIVE_ARGS+=(--signed)
fi
if [ "$SKIP_DMG" = true ]; then
  NATIVE_ARGS+=(--skip-dmg)
fi
MYGO_UPDATER_PRIVATE_KEY="$SIGNING_KEY" python3 tools/build-v3-native-desktop.py "${NATIVE_ARGS[@]}"
# Only replace old platform folders after successful verification.
mkdir -p "$ROOT_DIR/outputs"
for slug in darwin-arm64 windows-amd64; do
  if [ -d "$TMP_DIR/native/$slug" ]; then
    rm -rf "$ROOT_DIR/outputs/$slug"
    mv "$TMP_DIR/native/$slug" "$ROOT_DIR/outputs/$slug"
  fi
done
cp "$TMP_DIR/native/native-package-manifest.json" "$ROOT_DIR/outputs/native-package-manifest.json"

RELEASE_DIR="$ROOT_DIR/outputs/release"
rm -rf "$RELEASE_DIR"
mkdir -p "$RELEASE_DIR"

ASSET_FILES=()

if has_platform "darwin/arm64"; then
  DARWIN_DIR="$ROOT_DIR/outputs/darwin-arm64"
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
  ASSET_FILES+=("$MACOS_PKG")
  if [ "$SIGN" = true ]; then
    for extra in "${DARWIN_DIR}/openbar-${VERSION}-darwin-arm64.tar.gz" "${DARWIN_DIR}/install.sh" "${DARWIN_DIR}"/*.delta; do
      if [ -f "$extra" ]; then
        ASSET_FILES+=("$extra")
      fi
    done
  fi
fi

if has_platform "windows/amd64"; then
  WIN_DIR="$ROOT_DIR/outputs/windows-amd64"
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
  ASSET_FILES+=("$WIN_ZIP" "$WIN_EXE")
  if [ "$SIGN" = true ]; then
    for extra in "${WIN_DIR}/openbar-${VERSION}-windows-amd64.tar.gz" "${WIN_DIR}"/*.delta; do
      if [ -f "$extra" ]; then
        ASSET_FILES+=("$extra")
      fi
    done
  fi
fi

if [ ${#ASSET_FILES[@]} -gt 0 ]; then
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
fi

echo "==> Local build complete. Release packages in ${RELEASE_DIR}:"
for f in "${ASSET_FILES[@]}"; do
  echo "    - ${f}"
done
