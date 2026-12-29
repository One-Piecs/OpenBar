package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIOSHomeUsesGuestStorageWithHostTempDirectory(t *testing.T) {
	host := t.TempDir()
	guest := filepath.Join(host, "Documents", "Data", "Application", "openbar")
	for _, path := range []string{guest, host} {
		if err := os.MkdirAll(filepath.Join(path, "Library"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tmp := filepath.Join(host, "tmp")
	for _, tc := range []struct {
		name, fixed, env, want string
	}{
		{"guest overrides host temp", guest, guest, guest},
		{"fixed guest overrides host HOME", guest, host, guest},
		{"guest HOME works without fixed HOME", "", guest, guest},
		{"standard iOS derives home from temp", "", "", host},
		{"invalid explicit paths fall back", "relative", filepath.Join(host, "missing"), host},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectIOSHome(tc.fixed, tc.env, tmp); got != tc.want {
				t.Fatalf("data directory = %s, want %s", got, tc.want)
			}
		})
	}
}
