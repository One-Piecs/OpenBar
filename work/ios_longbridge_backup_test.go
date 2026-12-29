package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"candle/market"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

func TestLongbridgeCredentialConflictKeepsSDKLoginUsable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the simulated iOS layout uses symlinks")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, "Library", "Application Support", "OpenBar", "longbridge-oauth.json")
	settings := filepath.Join(filepath.Dir(cfg), "settings.json")
	if err := lbhub.SaveOAuthClientID(cfg, "test-client"); err != nil {
		t.Fatal(err)
	}
	active, backup := longbridgeTokenPaths(home, cfg)
	fresh := []byte(`{"access_token":"current","expires_at":1900000000}`)
	for path, data := range map[string][]byte{
		active: fresh,
		backup: []byte(`{"access_token":"older","expires_at":1890000000}`),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareLongbridgeStorage(home, settings, cfg); err == nil {
		t.Fatal("expected differing credentials to keep the SDK directory in place")
	}
	hub := market.NewEmbeddedLongbridgeHub(cfg, "", "")
	if !hub.HasSavedAuth() {
		t.Fatal("credential backup conflict hid the usable SDK login")
	}
	if err := copyLongbridgeToken(active, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(home, ".longbridge")); err != nil {
		t.Fatal(err)
	}
	if err := prepareLongbridgeStorage(home, settings, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(active)
	if err != nil || string(got) != string(fresh) || !hub.HasSavedAuth() {
		t.Fatalf("saved login was not restored after losing the SDK directory: %v", err)
	}
}

func TestIncompleteSDKCredentialDoesNotOverwriteBackup(t *testing.T) {
	root := t.TempDir()
	active, backup := filepath.Join(root, "active"), filepath.Join(root, "backup")
	valid := []byte(`{"access_token":"saved","expires_at":1900000000}`)
	if err := os.WriteFile(backup, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(active, []byte(`{"access_token":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyLongbridgeToken(active, backup); err == nil {
		t.Fatal("an incomplete SDK token passed validation")
	}
	got, err := os.ReadFile(backup)
	if err != nil || string(got) != string(valid) {
		t.Fatalf("valid backup was lost: %v", err)
	}
}
