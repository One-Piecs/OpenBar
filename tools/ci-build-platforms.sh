#!/usr/bin/env bash
# Build each MyGo target in an isolated tree: MyGo writes shared files in its
# output directory and may generate files under the application directory.
set -euo pipefail

if [ "$#" -lt 2 ] || [ "$#" -gt 3 ] || { [ "$#" -eq 3 ] && [ "$3" != "--intel" ]; }; then
  echo "Usage: $0 /absolute/path/to/mygo /absolute/path/to/output [--intel]" >&2
  exit 2
fi

mygo_bin="$1"
output="$2"
root="$(cd "$(dirname "$0")/.." && pwd)"
case "$mygo_bin:$output" in
  /*:/*) ;;
  *) echo "MyGo binary and output must be absolute paths" >&2; exit 2 ;;
esac
if [ ! -x "$mygo_bin" ]; then
  echo "MyGo is not executable: $mygo_bin" >&2
  exit 1
fi
targets=(darwin-arm64 windows-amd64 windows-arm64)
if [ "${3:-}" = "--intel" ]; then
  targets+=(darwin-amd64)
fi
for target in "${targets[@]}"; do
  if [ -e "$output/$target" ]; then
    echo "Output platform directory already exists: $output/$target" >&2
    exit 1
  fi
done
stage="$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/openbar-platforms.XXXXXX")"
cleanup() {
  rm -rf "$stage"
}
trap cleanup EXIT

for target in "${targets[@]}"; do
  mkdir -p "$stage/$target"
  cp -R "$root/work" "$stage/$target/work"
  cp -R "$root/licenses" "$stage/$target/licenses"
  cp "$root/LICENSE" "$root/CHANGELOG.fork.md" "$stage/$target/"
done

build_platform() {
  local target="$1"
  local platform="$2"
  echo "Starting $platform build"
  (cd "$stage/$target/work" && "$mygo_bin" build -skip-installer -skip-dmg -platform "$platform") \
    >"$stage/$target.log" 2>&1
}

pids=()
for target in "${targets[@]}"; do
  build_platform "$target" "${target/-/\/}" &
  pids+=("$!")
done
failed=0
for pid in "${pids[@]}"; do
  wait "$pid" || failed=1
done
for target in "${targets[@]}"; do
  echo "::group::$target build log"
  cat "$stage/$target.log"
  echo "::endgroup::"
done
if [ "$failed" -ne 0 ]; then
  echo "One or more MyGo platform builds failed" >&2
  exit 1
fi

mkdir -p "$output"
for target in "${targets[@]}"; do
  if [ ! -d "$stage/$target/outputs/$target" ]; then
    echo "Missing platform build output: $target" >&2
    exit 1
  fi
done
for target in "${targets[@]}"; do
  cp -R "$stage/$target/outputs/$target" "$output/$target"
done

for target in "${targets[@]}"; do
  [[ "$target" == darwin-* ]] || continue
  app="$output/$target/OpenBar.app"
  binary="$app/Contents/MacOS/OpenBar"
  bundle_id="$(python3 - "$app/Contents/Info.plist" <<'PY'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    print(plistlib.load(f)["CFBundleIdentifier"])
PY
  )"
  signature_id="$(rcodesign print-signature-info "$binary" | sed -n 's/^[[:space:]]*identifier: //p' | head -1)"
  if [ -z "$bundle_id" ] || [ "$signature_id" != "$bundle_id" ]; then
    echo "macOS code signature identifier mismatch: bundle=$bundle_id signature=$signature_id" >&2
    exit 1
  fi
  echo "Verified macOS signature identifier: $bundle_id"
done
