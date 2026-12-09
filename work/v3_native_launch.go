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
	"strconv"
	"strings"
	"time"

	"candle/market/v3feed"
)

// The preferences are device-local, separate from synchronized chart
// settings. No OAuth tokens are stored here. Profile identity is independent
// of credential rotation and is bound to a verified provider member.
type nativeDesktopPrefs struct {
	ClientID         string `json:"client_id"`
	MemberID         string `json:"member_id,omitempty"`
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

// Native intent is independent of build support and current Owner state.
func v3NativeDesktopRequested(set settings, child bool, externalURL string) bool {
	return !set.HubV2 && !set.V3HubEmbeddedOff && !child && strings.TrimSpace(externalURL) == "" && strings.TrimSpace(set.V3HubURL) == ""
}
func v3NativeDesktopSelected(set settings, child bool, externalURL string) bool {
	return v3feed.NativeDesktopBuild() && !set.HubOff && v3NativeDesktopRequested(set, child, externalURL)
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
	if p.MemberID != "" && (!validDesktopMember(p.MemberID) || p.ClientID == "" || p.Profile == "") {
		return false
	}
	if p.Profile == "" {
		return !p.RetentionAllowed
	}
	b, e := hex.DecodeString(p.Profile)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == p.Profile
}

// The active preferences and the account index share one atomic file. Old
// unbound profile metadata is retained for a later verified migration.
type nativeDesktopState struct {
	nativeDesktopPrefs
	Accounts map[string]nativeDesktopPrefs `json:"accounts,omitempty"`
	Legacy   map[string]nativeDesktopPrefs `json:"unbound_profiles,omitempty"`
}

func validDesktopMember(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == id
}
func readDesktopNativeState(file string) (nativeDesktopState, error) {
	path, err := nativePrefsPath(file)
	if err != nil {
		return nativeDesktopState{}, err
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nativeDesktopState{}, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return nativeDesktopState{}, v3feed.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	var state nativeDesktopState
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &state) != nil || !validDesktopPrefs(state.nativeDesktopPrefs) || len(state.Accounts) > 64 || len(state.Legacy) > 64 {
		return nativeDesktopState{}, v3feed.ErrInvalid
	}
	seen := map[string]bool{}
	for member, p := range state.Accounts {
		if !validDesktopPrefs(p) || p.MemberID != member || member == "" || seen[p.Profile] {
			return nativeDesktopState{}, v3feed.ErrInvalid
		}
		seen[p.Profile] = true
	}
	for profile, p := range state.Legacy {
		if !validDesktopPrefs(p) || p.MemberID != "" || profile == "" || p.Profile != profile || seen[profile] {
			return nativeDesktopState{}, v3feed.ErrInvalid
		}
		seen[profile] = true
	}
	if p := state.nativeDesktopPrefs; p.MemberID != "" {
		if state.Accounts[p.MemberID] != p {
			return nativeDesktopState{}, v3feed.ErrInvalid
		}
	} else if p.Profile != "" && seen[p.Profile] {
		return nativeDesktopState{}, v3feed.ErrInvalid
	}
	return state, nil
}
func readDesktopNativePrefs(file string) (nativeDesktopPrefs, error) {
	state, err := readDesktopNativeState(file)
	return state.nativeDesktopPrefs, err
}
func freshDesktopProfile() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func writeDesktopNativeState(file string, state nativeDesktopState) error {
	path, err := nativePrefsPath(file)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(raw) > 65536 || len(state.Accounts) > 64 || len(state.Legacy) > 64 {
		return v3feed.ErrInvalid
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeAtomic(path, raw)
}
func saveDesktopNativePrefs(file string, old, next nativeDesktopPrefs) (nativeDesktopPrefs, error) {
	state, err := readDesktopNativeState(file)
	if err != nil {
		return old, err
	}
	if state.nativeDesktopPrefs != old || next.ClientID != old.ClientID || next.MemberID != old.MemberID {
		return old, v3feed.ErrInvalid
	}
	next.Profile = old.Profile
	// An unverified legacy profile is never admitted for history writes.
	if next.MemberID == "" && next.RetentionAllowed {
		return old, v3feed.ErrInvalid
	}
	if !validDesktopPrefs(next) {
		return old, v3feed.ErrInvalid
	}
	state.nativeDesktopPrefs = next
	if next.MemberID != "" {
		state.Accounts[next.MemberID] = next
	}
	if err = writeDesktopNativeState(file, state); err != nil {
		return old, err
	}
	return next, nil
}

// Only the authenticated member probe may supply member. A new credential
// for a known member retains the exact profile, consent and database.
func saveAuthorizedDesktopPrefs(file string, old nativeDesktopPrefs, id, member string) (nativeDesktopPrefs, error) {
	state, err := readDesktopNativeState(file)
	if err != nil {
		return old, err
	}
	if state.nativeDesktopPrefs != old || id == "" || !validDesktopMember(member) {
		return old, v3feed.ErrInvalid
	}
	if state.Accounts == nil {
		state.Accounts = map[string]nativeDesktopPrefs{}
	}
	next, known := state.Accounts[member]
	if !known {
		profile, err := freshDesktopProfile()
		if err != nil {
			return old, err
		}
		next = nativeDesktopPrefs{MemberID: member, Profile: profile}
	}
	if old.MemberID == "" && old.Profile != "" {
		if state.Legacy == nil {
			state.Legacy = map[string]nativeDesktopPrefs{}
		}
		state.Legacy[old.Profile] = old
	}
	next.ClientID = id
	if !validDesktopPrefs(next) {
		return old, v3feed.ErrInvalid
	}
	state.Accounts[member] = next
	state.nativeDesktopPrefs = next
	if err = writeDesktopNativeState(file, state); err != nil {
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
	return v3feed.LocalOwnerConfig{DataDir: filepath.Join(filepath.Dir(file), "hub-v3", profile), Scope: "desktop-" + profile, ClientID: p.ClientID, ExpectedMemberID: p.MemberID, RetentionAllowed: p.RetentionAllowed && p.MemberID != ""}, nil
}
func openDesktopNative(file string) (nativeDesktopPrefs, *v3feed.LocalOwner, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return openDesktopNativeContext(ctx, file)
}

func openDesktopNativeContext(ctx context.Context, file string) (nativeDesktopPrefs, *v3feed.LocalOwner, string) {
	p, err := readDesktopNativePrefs(file)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥本机配置无效，请检查设置"
	}
	c, err := desktopNativeConfig(file, p)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥数据目录不可用"
	}
	o, err := v3feed.OpenLocalOwner(ctx, c)
	if err != nil {
		return p, v3feed.UnavailableLocalOwner(), "长桥行情引擎启动失败，请检查授权及是否有其他 Hub 正在运行"
	}
	if p.MemberID == "" && p.ClientID != "" {
		return p, o, "旧历史缓存尚未验证账户归属，请重新授权；旧数据保留但暂不读取"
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
