#!/usr/bin/env bash
# Compatibility entry point: all desktop packaging uses the pinned Native builder.
set -euo pipefail
if [ "$#" -ne 2 ]; then
  echo "Usage: $0 /absolute/path/to/mygo /absolute/path/to/output" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
args=(auto "$1" "$2" --skip-dmg)
if [ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
  args+=(--signed)
fi
exec python3 "$root/tools/build-v3-native-desktop.py" "${args[@]}"
