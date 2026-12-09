package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"candle/market/v3feed"
)

// The preferences are device-local, separate from synchronized chart
// settings. No OAuth tokens or secrets are stored here. A new retention
// grant or client ID creates a new cache profile, not an automatic import.
type nativeDesktopPrefs struct {
	ClientID         string `json:"client_id"`
	RetentionAllowed bool   `json:"retention_allowed"`
	Profile          string `json:"profile"`
}

func rejectRetiredNativeLaunch(args []string) error {
	for _, arg := range args {
		if strings.HasPrefix(arg, "--v3-native-hub") {
			return errors.New("Native V3 is now managed by the desktop application; open OpenBar normally")
		}
	}
	return nil
}
func v3NativeDesktopSelected(set settings, child bool, externalURL string) bool {
	return v3feed.NativeDesktopBuild() && !set.HubOff && !set.HubV2 && !child && strings.TrimSpace(externalURL) == ""
}
func nativePrefsPath(settingsFile string) (string, error) {
	if !filepath.IsAbs(settingsFile) {
		return "", v3feed.ErrInvalid
	}
	return filepath.Join(filepath.Dir(settingsFile), "longbridge-native.json"), nil
}
func validDesktopPrefs(p nativeDesktopPrefs) bool {
	if len(p.ClientID) > 128 || strings.TrimSpace(p.ClientID) != p.ClientID || strings.ContainsAny(p.ClientID, "\x00\r\n") {
		return false
	}
	if p.Profile == "" {
		return !p.RetentionAllowed
	}
	b, e := hex.DecodeString(p.Profile)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == p.Profile
}
func readDesktopNativePrefs(file string) (nativeDesktopPrefs, error) {
	path, err := nativePrefsPath(file)
	if err != nil {
		return nativeDesktopPrefs{}, err
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nativeDesktopPrefs{}, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return nativeDesktopPrefs{}, v3feed.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	var p nativeDesktopPrefs
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &p) != nil || !validDesktopPrefs(p) {
		return nativeDesktopPrefs{}, v3feed.ErrInvalid
	}
	return p, nil
}
func saveDesktopNativePrefs(file string, old, next nativeDesktopPrefs) (nativeDesktopPrefs, error) {
	path, err := nativePrefsPath(file)
	if err != nil {
		return old, err
	}
	next.ClientID = strings.TrimSpace(next.ClientID)
	// A profile is local and generated internally, never supplied by users.
	next.Profile = old.Profile
	if next.ClientID != old.ClientID || next.RetentionAllowed != old.RetentionAllowed || next.Profile == "" {
		b := make([]byte, 16)
		if _, err = rand.Read(b); err != nil {
			return old, err
		}
		next.Profile = hex.EncodeToString(b)
	}
	if !validDesktopPrefs(next) {
		return old, v3feed.ErrInvalid
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return old, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return old, err
	}
	if err = writeAtomic(path, raw); err != nil {
		return old, err
	}
	return next, nil
}
func desktopNativeConfig(file string, p nativeDesktopPrefs) (v3feed.LocalOwnerConfig, error) {
	if !filepath.IsAbs(file) || !validDesktopPrefs(p) {
		return v3feed.LocalOwnerConfig{}, v3feed.ErrInvalid
	}
	profile := p.Profile
	if profile == "" {
		profile = "unretained"
	}
	return v3feed.LocalOwnerConfig{DataDir: filepath.Join(filepath.Dir(file), "hub-v3", profile), Scope: "desktop-" + profile, ClientID: p.ClientID, RetentionAllowed: p.RetentionAllowed}, nil
}
func openDesktopNative(file string) (nativeDesktopPrefs, *v3feed.LocalOwner, string) {
	p, err := readDesktopNativePrefs(file)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥本机配置无效，请检查设置"
	}
	c, err := desktopNativeConfig(file, p)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥数据目录不可用"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	o, err := v3feed.OpenLocalOwner(ctx, c)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥行情引擎启动失败，请检查授权及是否有其他 Hub 正在运行"
	}
	if !p.RetentionAllowed {
		return p, o, "尚未允许历史行情保留，可在设置中选择"
	}
	return p, o, ""
}
func closeV3NativeOwner(owner *v3feed.LocalOwner) {
	if owner == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := owner.Close(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "Native V3 owner drain incomplete")
	}
}
