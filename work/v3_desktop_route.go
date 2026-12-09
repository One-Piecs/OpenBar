package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"candle/market/v3feed"
)

// A manual endpoint is a complete credential pair. Never combine its URL
// with an environment token or implicitly downgrade HTTPS.
func configuredV3Feed(v v3ChartFeed, s settings, explicitEnv string) v3ChartFeed {
	if strings.TrimSpace(explicitEnv) != "" || strings.TrimSpace(s.V3HubURL) == "" {
		return v
	}
	v.base = strings.TrimSpace(s.V3HubURL)
	v.token = strings.TrimSpace(s.V3HubToken)
	v.lanCA = strings.TrimSpace(s.V3HubCA)
	v.lanToken = v.token
	return v
}
func applyHubConfig(s settings, c hubConfig) settings {
	s.HubOff, s.HubV2 = c.off, c.v2
	s.HubURL, s.HubToken = strings.TrimSpace(c.url), strings.TrimSpace(c.token)
	s.HubEmbeddedOff, s.HubRegion = c.embeddedOff, c.region
	s.V3HubURL, s.V3HubToken, s.V3HubCA = strings.TrimSpace(c.v3URL), strings.TrimSpace(c.v3Token), strings.TrimSpace(c.v3CA)
	s.V3HubEmbeddedOff = c.v3EmbeddedOff
	return s
}

// Drafts do not alter live routing. A current Native owner must fully drain
// before accepting another route. Starting a new Native owner from an
// existing V2/external session is deferred to ordinary application reopen.
func (a *application) applyHubDraft() error {
	if a.hubDraft == a.currentHubConfig() {
		return nil
	}
	if a.v3LocalChild || a.nativeAuthBusy || a.nativeStart != nil || a.hubOAuthLoggingIn {
		return v3feed.ErrInvalid
	}
	next := applyHubConfig(a.set, a.hubDraft)
	wantNative := v3NativeDesktopSelected(next, false, os.Getenv("OPENBAR_V3_HUB_URL"))
	if a.v3NativeOwner != nil && !wantNative {
		a.stopQuoteWatch()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := a.v3NativeOwner.Close(ctx)
		cancel()
		if err != nil {
			return err
		}
		a.v3NativeOwner = nil
	}
	if wantNative && a.v3NativeOwner == nil && a.embeddedHub != nil {
		if err := a.embeddedHub.SetEnabled(false); err != nil {
			return err
		}
	}
	a.set = next
	return nil
}

// Local logout detaches the active credential. It does not delete the
// account index, database or old token cache; provider revocation is separate.
func logoutDesktopNativePrefs(file string, old nativeDesktopPrefs) (nativeDesktopPrefs, error) {
	state, err := readDesktopNativeState(file)
	if err != nil {
		return old, err
	}
	if state.nativeDesktopPrefs != old {
		return old, v3feed.ErrInvalid
	}
	if old.MemberID == "" && old.Profile != "" {
		if state.Legacy == nil {
			state.Legacy = map[string]nativeDesktopPrefs{}
		}
		state.Legacy[old.Profile] = old
	}
	state.nativeDesktopPrefs = nativeDesktopPrefs{}
	if err = writeDesktopNativeState(file, state); err != nil {
		return old, err
	}
	return state.nativeDesktopPrefs, nil
}
func (a *application) logoutNativeDesktop() {
	if a.nativeAuthBusy || a.nativeStart != nil || a.v3NativeOwner == nil {
		return
	}
	a.stopQuoteWatch()
	a.resetV3PermissionView()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := a.v3NativeOwner.Close(ctx)
	cancel()
	if err != nil {
		a.nativeStartupMessage = "长桥行情引擎停止失败，请重新打开 OpenBar"
		return
	}
	a.v3NativeOwner = v3feed.UnavailableLocalOwner()
	next, err := logoutDesktopNativePrefs(a.file, a.nativePrefs)
	if err != nil {
		a.nativeStartupMessage = "保存长桥设置失败"
		a.reloadHubCharts()
		return
	}
	a.nativePrefs, a.nativeDraft = next, next
	a.nativeStartupMessage = "已退出本机长桥登录，历史缓存保留"
	a.reloadHubCharts()
}

func (a *application) applyHubAction() error {
	if a.hubDraft == a.currentHubConfig() {
		return nil
	}
	old, draft := a.currentHubConfig(), a.hubDraft
	persisted := defaultSettings()
	raw, err := os.ReadFile(a.file)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil || !json.Valid(raw):
		return v3feed.ErrInvalid
	default:
		persisted = parseSettings(raw)
	}
	if err = a.applyHubDraft(); err != nil {
		return err
	}
	if err = saveSettings(a.file, applyHubConfig(persisted, a.currentHubConfig())); err != nil {
		a.hubDraft = old
		_ = a.applyHubDraft()
		a.hubDraft = draft
		a.syncHubConfig()
		if a.v3NativeOwner == nil {
			a.beginNativeStartup()
		}
		a.reloadHubCharts()
		return err
	}
	a.beforeHub = a.currentHubConfig()
	a.hubDraft = a.beforeHub
	a.syncHubConfig()
	a.resetV3PermissionView()
	a.reloadHubCharts()
	return nil
}
