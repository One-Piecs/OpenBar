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
