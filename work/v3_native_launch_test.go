package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"candle/market/v3feed"
)

func TestDesktopNativeSelection(t *testing.T) {
	if v3NativeDesktopSelected(settings{}, false, "") != v3feed.NativeDesktopBuild() {
		t.Fatal("default route")
	}
	for _, s := range []settings{{HubOff: true}, {HubV2: true}} {
		if v3NativeDesktopSelected(s, false, "") {
			t.Fatal("explicit legacy selection ignored")
		}
	}
	if v3NativeDesktopSelected(settings{}, true, "") || v3NativeDesktopSelected(settings{}, false, "https://hub.example") {
		t.Fatal("competing route")
	}
	if rejectRetiredNativeLaunch([]string{"--v3-native-hub"}) == nil || rejectRetiredNativeLaunch(nil) != nil {
		t.Fatal("retired entry")
	}
}
func TestDesktopNativeLocalPreferences(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	p, err := readDesktopNativePrefs(file)
	if err != nil || p.RetentionAllowed {
		t.Fatal(p, err)
	}
	c, err := desktopNativeConfig(file, p)
	if err != nil || c.RetentionAllowed || c.Scope != "desktop-unretained" || c.DataDir != filepath.Join(filepath.Dir(file), "hub-v3", "unretained") {
		t.Fatal(c, err)
	}
	first, err := saveAuthorizedDesktopPrefs(file, p, "fixture", "123")
	if err != nil || first.Profile == "" || first.RetentionAllowed {
		t.Fatal(first, err)
	}
	draft := first
	draft.RetentionAllowed = true
	retained, err := saveDesktopNativePrefs(file, first, draft)
	if err != nil || retained.Profile != first.Profile || !retained.RetentionAllowed {
		t.Fatal(retained, err)
	}
	renewed, err := saveAuthorizedDesktopPrefs(file, retained, "new-credential", "123")
	if err != nil || renewed.Profile != retained.Profile || !renewed.RetentionAllowed {
		t.Fatal(renewed, err)
	}
	a, err := desktopNativeConfig(file, retained)
	if err != nil {
		t.Fatal(err)
	}
	b, err := desktopNativeConfig(file, renewed)
	if err != nil || a.Scope != b.Scope || a.DataDir != b.DataDir || b.ExpectedMemberID != "123" {
		t.Fatal(a, b, err)
	}
	other, err := saveAuthorizedDesktopPrefs(file, renewed, "other", "456")
	if err != nil || other.Profile == renewed.Profile || other.RetentionAllowed {
		t.Fatal(other, err)
	}
	back, err := saveAuthorizedDesktopPrefs(file, other, "again", "123")
	if err != nil || back.Profile != renewed.Profile || !back.RetentionAllowed {
		t.Fatal(back, err)
	}
	off := back
	off.RetentionAllowed = false
	off, err = saveDesktopNativePrefs(file, back, off)
	if err != nil || off.Profile != back.Profile {
		t.Fatal(off, err)
	}
	got, err := readDesktopNativePrefs(file)
	if err != nil || got != off {
		t.Fatal(got, err)
	}
	if _, err = desktopNativeConfig("relative", p); !errors.Is(err, v3feed.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestLegacyUnboundHistoryNotAdopted(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	old := nativeDesktopPrefs{ClientID: "legacy", RetentionAllowed: true, Profile: "0123456789abcdef0123456789abcdef"}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	path, err := nativePrefsPath(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	config, err := desktopNativeConfig(file, old)
	if err != nil || config.RetentionAllowed {
		t.Fatal(config, err)
	}
	next, err := saveAuthorizedDesktopPrefs(file, old, "fresh", "123")
	if err != nil || next.Profile == old.Profile || next.RetentionAllowed {
		t.Fatal(next, err)
	}
	state, err := readDesktopNativeState(file)
	if err != nil || state.Legacy[old.Profile] != old {
		t.Fatal(state, err)
	}
}
