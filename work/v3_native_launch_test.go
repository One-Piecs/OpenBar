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
	if v3NativeDesktopSelected(defaultSettings(), false, "") {
		t.Fatal("production default must not start V3")
	}
	if v3NativeDesktopSelected(settings{HubV2: false}, false, "") != v3feed.NativeDesktopBuild() {
		t.Fatal("explicit V3 route")
	}
	for _, s := range []settings{{HubOff: true}, {HubV2: true}, {V3HubEmbeddedOff: true}, {V3HubURL: "http://127.0.0.1:44131"}} {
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

func TestConfiguredV3FeedIndependentCredentials(t *testing.T) {
	env := v3ChartFeed{base: "http://127.0.0.1:44131", token: "env", lanCA: "env-ca", lanToken: "env-lan"}
	s := settings{HubURL: "http://127.0.0.1:44130", HubToken: "v2", V3HubURL: "https://192.168.1.2:44131", V3HubToken: "v3", V3HubCA: "ca"}
	v := configuredV3Feed(env, s, "")
	if v.base != s.V3HubURL || v.token != "v3" || v.lanToken != "v3" || v.lanCA != "ca" {
		t.Fatal("manual route")
	}
	v = configuredV3Feed(env, s, env.base)
	if v.base != env.base || v.token != env.token || v.lanToken != env.lanToken {
		t.Fatal("explicit environment route")
	}
	s.V3HubToken = ""
	v = configuredV3Feed(env, s, "")
	if v.token != "" || v.lanToken != "" {
		t.Fatal("mixed credentials")
	}
	restored := machineOwn(settings{}, s)
	if restored.HubURL != s.HubURL || restored.HubToken != s.HubToken || restored.V3HubURL != s.V3HubURL || restored.V3HubCA != s.V3HubCA {
		t.Fatal("machine-local settings lost")
	}
}
func TestNativeLogoutRetainsMemberHistory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	p, err := saveAuthorizedDesktopPrefs(file, nativeDesktopPrefs{}, "first", "123")
	if err != nil {
		t.Fatal(err)
	}
	next := p
	next.RetentionAllowed = true
	p, err = saveDesktopNativePrefs(file, p, next)
	if err != nil {
		t.Fatal(err)
	}
	off, err := logoutDesktopNativePrefs(file, p)
	if err != nil || off != (nativeDesktopPrefs{}) {
		t.Fatal(off, err)
	}
	s, err := readDesktopNativeState(file)
	if err != nil || s.Accounts["123"] != p {
		t.Fatal("account index lost", err)
	}
	back, err := saveAuthorizedDesktopPrefs(file, off, "renewed", "123")
	if err != nil || back.Profile != p.Profile || !back.RetentionAllowed {
		t.Fatal(back, err)
	}
}

func TestNativeDesktopEffectiveSession(t *testing.T) {
	t.Setenv("OPENBAR_V3_HUB_URL", "")
	a := testApp()
	a.set.HubV2 = false
	a.set.HubOff = false
	a.set.StocksETH = true
	a.set.V3HubURL = ""
	a.set.V3HubEmbeddedOff = false
	v := a.chartV3Feed(true)
	if v3feed.NativeDesktopBuild() && (v.owner == nil || !v.extended) {
		t.Fatal("native route must preserve the requested session")
	}
	if !a.set.StocksETH {
		t.Fatal("global extended-session preference was changed")
	}
}
