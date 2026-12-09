package main

import (
	"errors"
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
	draft := p
	draft.ClientID = "fixture"
	draft.RetentionAllowed = true
	next, err := saveDesktopNativePrefs(file, p, draft)
	if err != nil || next.Profile == "" {
		t.Fatal(next, err)
	}
	got, err := readDesktopNativePrefs(file)
	if err != nil || got != next {
		t.Fatal(got, err)
	}
	draft = next
	draft.ClientID = "other"
	changed, err := saveDesktopNativePrefs(file, next, draft)
	if err != nil || changed.Profile == next.Profile {
		t.Fatal(changed, err)
	}
	if _, err = desktopNativeConfig("relative", p); !errors.Is(err, v3feed.ErrInvalid) {
		t.Fatal(err)
	}
}
