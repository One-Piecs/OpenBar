package main

import (
	"path/filepath"
	"testing"
)

func TestV3NativeLaunchExplicit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "market")
	c, err := parseV3NativeLaunch([]string{"--v3-native-hub", "-data-dir", dir, "-scope", "fixture", "-allow-retention", "-confirm-owner-stopped"})
	if err != nil || c == nil || c.DataDir != dir || c.Scope != "fixture" {
		t.Fatal(c, err)
	}
	for _, args := range [][]string{
		{"--v3-native-hub", "-data-dir", dir, "-scope", "fixture", "-allow-retention"},
		{"--v3-native-hub", "-data-dir", dir, "-scope", "fixture", "-allow-retention", "-confirm-owner-stopped", "--v3-local-hub"},
		{"other", "--v3-native-hub"},
	} {
		if _, err := parseV3NativeLaunch(args); err == nil {
			t.Fatal(args)
		}
	}
}
