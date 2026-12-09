package main

import (
	"context"
	"errors"
	"os"
	"time"

	"candle/market/v3feed"
)

// Do not allow a new authorization while the old owner is still draining.
// The caller never receives or persists an access/refresh token.
func authorizeDesktopProfile(ctx context.Context, close func(context.Context) error, authorize func(context.Context, func(string)) (string, error), open func(string)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	drain, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := close(drain)
	cancel()
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	id, err := authorize(ctx, open)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if id == "" {
		return "", v3feed.ErrInvalid
	}
	return id, nil
}

func (a *application) startNativeOAuth() {
	if a.nativeClosing || a.nativeAuthBusy || a.nativeStart != nil {
		return
	}
	if !v3NativeDesktopSelected(applyHubConfig(a.set, a.hubDraft), a.v3LocalChild, os.Getenv("OPENBAR_V3_HUB_URL")) {
		a.nativeStartupMessage = "请先启用 Longbridge Hub 并确认设置。"
		return
	}
	if err := a.applyHubAction(); err != nil {
		a.nativeStartupMessage = "行情源切换失败，已保留原配置"
		return
	}
	if a.v3NativeOwner == nil {
		// A missing Owner must not prevent first authorization. Establish
		// a fail-closed facade only after disabling the old V2 admission.
		if a.embeddedHub != nil {
			if err := a.embeddedHub.SetEnabled(false); err != nil {
				a.nativeStartupMessage = "长桥行情引擎停止失败，请重新打开 OpenBar"
				return
			}
		}
		p, err := readDesktopNativePrefs(a.file)
		if err != nil {
			a.nativeStartupMessage = "长桥本机配置无效，请检查设置"
			return
		}
		a.nativePrefs, a.nativeDraft = p, p
		a.v3NativeOwner = v3feed.UnavailableLocalOwner()
	}
	// Remove the previous facade before launching the worker. All new
	// chart/quote work fails closed, never selecting localhost HTTP.
	old := a.v3NativeOwner
	a.stopQuoteWatch()
	drain, stop := context.WithTimeout(context.Background(), 10*time.Second)
	err := old.Close(drain)
	stop()
	if err != nil {
		a.nativeStartupMessage = "长桥行情引擎停止失败，请重新打开 OpenBar"
		return
	}
	a.v3NativeOwner = v3feed.UnavailableLocalOwner()
	a.nativeDraft = a.nativePrefs
	a.stopQuoteWatch()
	a.resetV3PermissionView()
	a.reloadHubCharts()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	done := make(chan struct{})
	a.nativeAuthBusy, a.nativeAuthCancel, a.nativeAuthDone = true, cancel, done
	a.nativeAuthURL = ""
	a.nativeStartupMessage = "正在等待长桥授权"
	a.spawn(func() {
		defer close(done)
		id, err := authorizeDesktopProfile(ctx, old.Close, v3feed.AuthorizeLocalDesktop, func(u string) {
			a.post(func() {
				if ctx.Err() != nil || a.nativeAuthDone != done {
					return
				}
				a.nativeAuthURL = u
				if a.openExternal != nil {
					if err := a.openExternal(u); err != nil {
						a.nativeStartupMessage = "无法自动打开浏览器，请点击打开授权页"
					}
				}
			})
		})
		var member string
		if err == nil {
			member, err = v3feed.ResolveLocalMember(ctx, id)
		}
		a.post(func() {
			if a.nativeAuthDone != done {
				return
			}
			cancelled := ctx.Err() != nil || errors.Is(err, context.Canceled)
			cancel()
			a.nativeAuthBusy, a.nativeAuthCancel, a.nativeAuthDone = false, nil, nil
			a.nativeAuthURL = ""
			if cancelled {
				a.nativeStartupMessage = "长桥授权已取消，正在恢复此前配置"
				a.beginNativeStartup()
				return
			}
			if err != nil {
				a.nativeStartupMessage = "长桥授权失败，正在恢复此前配置"
				a.beginNativeStartup()
				return
			}
			// Credential rotation is independent of member-owned history.
			next, err := saveAuthorizedDesktopPrefs(a.file, a.nativePrefs, id, member)
			if err != nil {
				a.nativeStartupMessage = "保存长桥设置失败"
				a.beginNativeStartup()
				return
			}
			a.nativePrefs, a.nativeDraft = next, next
			a.nativeStartupMessage = "长桥授权已保存，正在启动行情引擎"
			a.beginNativeStartup()
		})
	})
}

func (a *application) cancelNativeOAuth() {
	if a.nativeAuthCancel != nil {
		a.nativeAuthCancel()
	}
	a.nativeAuthURL = ""
}

// The worker does not wait for a GUI post. On quit, cancel and wait for
// bounded teardown of the transient authorization callback.
func (a *application) closeNativeOAuth() {
	a.cancelNativeOAuth()
	if a.nativeAuthDone != nil {
		select {
		case <-a.nativeAuthDone:
		case <-time.After(10 * time.Second):
		}
	}
}
