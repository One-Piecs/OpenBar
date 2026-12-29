//go:build ios

package main

// modernc.org/sqlite does not support iOS; keep the JSON cache there.
const sqliteKlineCacheSupported = false
