#!/bin/sh
set -eu

app=${1:?missing app bundle path}

if [ "$(uname -s)" = Darwin ]; then
	identifier=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")
	exec codesign --force --sign - --identifier "$identifier" "$app"
fi

if command -v rcodesign >/dev/null 2>&1; then
	exec rcodesign sign "$app"
fi

echo 'rcodesign is required to sign macOS bundles on non-macOS hosts' >&2
exit 1
