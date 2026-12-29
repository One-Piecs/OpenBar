package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureLongbridgeHomeMigratesAndRecreatesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs extra privileges on Windows")
	}
	home := t.TempDir()
	settingsFile := filepath.Join(home, "Library", "Application Support", "OpenBar", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(home, ".longbridge", "openapi", "tokens", "client")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte(`{"access_token":"keep"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureLongbridgeHome(home, settingsFile); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".longbridge")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("want symlink at %s, got %v %v", link, fi, err)
	}
	got, err := os.ReadFile(filepath.Join(link, "openapi", "tokens", "client"))
	if err != nil || string(got) != `{"access_token":"keep"}` {
		t.Fatalf("token after migration = %q, %v", got, err)
	}
	// A later IPA update may drop the root symlink; the token in Application Support stays.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := ensureLongbridgeHome(home, settingsFile); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(link, "openapi", "tokens", "client"))
	if err != nil || string(got) != `{"access_token":"keep"}` {
		t.Fatalf("token after symlink restore = %q, %v", got, err)
	}
}

func TestLongbridgeLinkSurvivesContainerRelocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs extra privileges on Windows")
	}
	parent := t.TempDir()
	home := filepath.Join(parent, "before")
	file := filepath.Join(home, "Library", "Application Support", "OpenBar", "settings.json")
	if err := ensureLongbridgeHome(home, file); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(".longbridge", "openapi", "tokens", "client")
	path := filepath.Join(home, token)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(parent, "after")
	if err := os.Rename(home, next); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(next, token))
	if err != nil || string(got) != "sentinel" {
		t.Fatalf("SDK path after container relocation: %v", err)
	}
}

func TestLongbridgeMigrationKeepsLegacyOnFailure(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "Library", "OpenBar", "settings.json")
	legacy := filepath.Join(home, ".longbridge", "openapi", "tokens", "client")
	target := filepath.Join(filepath.Dir(file), "longbridge", "openapi", "tokens", "client")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ensureLongbridgeHome(home, file); err == nil {
		t.Fatal("migration accepted a directory in place of the credential")
	}
	got, err := os.ReadFile(legacy)
	if err != nil || string(got) != "sentinel" {
		t.Fatalf("legacy credential after failed migration: %v", err)
	}
}

func TestMobileCacheMigrationReopensInventory(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "Library", "Application Support", "OpenBar", "settings.json")
	old := filepath.Join(home, "Library", "Caches", "OpenBar")
	root := filepath.Join(old, "klines")
	key := klineCacheKey{Source: "Binance", Market: "spot", Symbol: "BTCUSDT", Interval: "1m", Profile: "default"}
	members := map[string]bool{key.Symbol: true}
	var cache klineCache
	cache.configure(root, members)
	bars := fakeBars(10, 60_000)
	snapshot := klineSnapshot{Version: klineCacheVersion, Key: key, Bars: bars}
	if _, ok := cache.store(key.path(root), snapshot); !ok {
		t.Fatal("could not seed legacy cache")
	}
	before, err := cache.scan()
	if err != nil || len(before) != 1 || before[0].Bytes == 0 {
		t.Fatalf("legacy inventory: %+v, %v", before, err)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(file), "cache", "klines"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := migrateMobileCache(old, file)
	if err != nil || dir == old {
		t.Fatalf("migration: %s, %v", dir, err)
	}
	var reopened klineCache
	root = filepath.Join(dir, "klines")
	reopened.configure(root, members)
	after, err := reopened.scan()
	if err != nil || len(after) != 1 || after[0].Identity != before[0].Identity || after[0].Bytes != before[0].Bytes {
		t.Fatalf("reopened inventory: %+v, %v", after, err)
	}
	if snap, ok := reopened.read(key.path(root), key); !ok || len(snap.Bars) != len(bars) {
		t.Fatal("migrated K lines could not be read")
	}
}
