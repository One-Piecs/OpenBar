package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"candle/lang"
	"candle/market/v3feed"
	"github.com/egoist/mygo/ui"
)

type v3PermissionViewState struct {
	gen             uint64
	cancel          context.CancelFunc
	busy            bool
	report          *v3feed.PermissionReport
	probe           *v3feed.PermissionProbeReport
	symbol, message string
}

func (a *application) resetV3PermissionView() {
	v := &a.v3PermissionUI
	if v.cancel != nil {
		v.cancel()
	}
	gen := v.gen + 1
	*v = v3PermissionViewState{gen: gen}
}

// Called only by an explicit button click. The worker never mutates UI state;
// closing settings, disabling Hub or switching V2 invalidates the result.
func (a *application) queryV3PermissionView(probe, refresh bool) {
	v := &a.v3PermissionUI
	if v.busy || !a.dialog || a.set.HubV2 || probe && refresh {
		return
	}
	if a.set.HubOff {
		v.message = "请先启用 Longbridge Hub 并确认设置。"
		return
	}
	if a.hubDraft != a.currentHubConfig() || a.nativeStart != nil || a.nativeAuthBusy {
		v.message = "请确认设置后再测试行情或登录。"
		return
	}
	if v3NativeDesktopRequested(a.set, a.v3LocalChild, os.Getenv("OPENBAR_V3_HUB_URL")) && !v3feed.NativeDesktopBuild() {
		v.message = "当前安装版本未集成 V3 内嵌引擎，请使用支持内嵌行情的版本。"
		return
	}
	if a.nativeClosing {
		return
	}
	if refresh && (v.report == nil || !v.report.Permissions.RefreshSupported) {
		return
	}
	feed := a.chartV3Feed(false)
	symbol := strings.ToUpper(strings.TrimSpace(v.symbol))
	if probe && symbol == "" {
		v.message = "请输入证券代码"
		return
	}
	v.gen++
	gen := v.gen
	timeout := 8 * time.Second
	if refresh {
		timeout = 14 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	v.cancel = cancel
	v.busy = true
	v.message = ""
	if probe {
		v.probe = nil
	} else if !refresh {
		v.report = nil
	}
	a.spawn(func() {
		defer cancel()
		var report v3feed.PermissionReport
		var result v3feed.PermissionProbeReport
		c, e := feed.marketClient(1)
		if e == nil {
			defer c.Close()
			if probe {
				result, e = c.ProbePermission(ctx, symbol)
			} else if refresh {
				report, e = c.RefreshPermissions(ctx)
			} else {
				report, e = c.Permissions(ctx)
			}
		}
		a.post(func() {
			v := &a.v3PermissionUI
			if v.gen != gen || !a.dialog || a.set.HubOff || a.set.HubV2 {
				return
			}
			v.busy = false
			v.cancel = nil
			if e != nil {
				v.message = "V3 权限诊断不可用"
				switch {
				case errors.Is(e, v3feed.ErrNativeOwnerClosed):
					v.message = "长桥行情引擎未就绪"
				case errors.Is(e, context.DeadlineExceeded):
					v.message = "长桥行情查询超时"
				case errors.Is(e, v3feed.ErrInvalid):
					v.message = "长桥权限响应或连接配置无效"
				case errors.Is(e, v3feed.ErrLimit):
					v.message = "行情请求预算已用尽"
				}
				if refresh {
					v.message = "刷新失败，保留此前权限快照"
					if errors.Is(e, v3feed.ErrLimit) {
						v.message = "权限刷新限频，请至少间隔 60 秒"
					}
				}
				return
			}
			if probe {
				v.probe = &result
			} else {
				v.report = &report
			}
		})
	})
}

func v3PermissionMarketLabel(key string) string {
	if key == "USOption" {
		return lang.T("美股期权")
	}
	return hubMarketLabel(key)
}
func v3PermissionStateLabel(state string) string {
	switch state {
	case "profile_reported":
		return lang.T("已读取权限快照")
	case "auth_required":
		return lang.T("尚未完成 OAuth 授权")
	case "quote_access_observed":
		return lang.T("已取得指定证券报价")
	case "permission_denied":
		return lang.T("供应商明确拒绝行情权限")
	case "symbol_not_found":
		return lang.T("供应商未找到证券")
	default:
		return lang.T("权限未知")
	}
}
func (a *application) v3PermissionPanel(c *ui.Context, t *ui.Theme, k palette) {
	v := &a.v3PermissionUI
	row(c, "行情权限", func() {
		if ui.Button(c.Key("v3-permissions"), lang.T("测试并查询行情")).Clicked() && !v.busy {
			a.queryV3PermissionView(false, false)
		}
		switch {
		case v.busy:
			ui.Text(c, lang.T("正在查询…")).FontSize(12).TextColor(t.TextMuted)
		case v.message != "":
			ui.Text(c, lang.T(v.message)).FontSize(12).TextColor(k.amber).MaxWidth(210)
		case v.report != nil:
			ui.Text(c, v3PermissionStateLabel(v.report.Permissions.State)).FontSize(12).TextColor(k.upInk)
		}
	})

	if v.report != nil {
		p := v.report.Permissions
		ui.Column(c).FillWidth().Padding(10, 12).Gap(6).Radius(6).Background(k.field).Children(func() {
			ui.Text(c, v3PermissionStateLabel(p.State)).FontWeight(600).FontSize(12)
			if p.QuoteLevel != "" {
				ui.Text(c, lang.F("行情等级：%s", p.QuoteLevel)).FontSize(12).MaxWidth(440)
			}
			if p.ObservedAt != "" {
				ui.Text(c, lang.F("权限观察时间：%s", p.ObservedAt)).FontSize(11).MaxWidth(440)
			}
			if p.SubscribeLimit != nil {
				ui.Text(c, lang.F("订阅限制：%d", *p.SubscribeLimit)).FontSize(12)
			}
			if p.HistoryCandlestickLimit != nil {
				ui.Text(c, lang.F("历史 K 线限制：%d", *p.HistoryCandlestickLimit)).FontSize(12)
			}
			if !p.RawProfileAvailable {
				ui.Text(c, lang.T("当前 Hub 未返回完整套餐信息。")).FontSize(12).TextColor(k.amber)
			}
			for _, m := range p.Markets {
				ui.Text(c, v3PermissionMarketLabel(m.Key)).FontSize(12).FontWeight(600)
				if m.Warning != "" {
					ui.Text(c, m.Warning).FontSize(11.5).TextColor(k.amber).MaxWidth(420)
				}
				for _, pkg := range m.Packages {
					v3PermissionPackageRow(c, t, k, pkg)
				}
			}
			if len(p.Packages) > 0 {
				ui.Text(c, lang.T("已开通行情包")).FontSize(12).FontWeight(600)
				for _, pkg := range p.Packages {
					v3PermissionPackageRow(c, t, k, pkg)
				}
			}
		})
	}
	if v.report == nil {
		return
	}
	if v.report.Permissions.RefreshSupported && !v.busy && ui.Button(c.Key("v3-permissions-refresh"), lang.T("刷新权限")).Clicked() {
		a.queryV3PermissionView(false, true)
	}
	ui.Text(c, lang.T("指定证券验证会使用一次行情请求预算，不订阅、不补历史；不能证明实时权限。")).FontSize(12).TextColor(t.TextMuted).MaxWidth(440).Padding(6, 0, 0, 0)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.TextInput(c.Key("v3-permission-symbol"), &v.symbol).Width(160).Height(28).Placeholder("AAPL.US").Label(lang.T("证券代码"))
		if !v.busy && ui.Button(c.Key("v3-permission-probe"), lang.T("验证指定证券")).Clicked() {
			a.queryV3PermissionView(true, false)
		}
	})
	if v.probe != nil {
		p := v.probe
		ui.Text(c, fmt.Sprintf("%s · %s", p.Symbol, v3PermissionStateLabel(p.State))).FontSize(12).MaxWidth(440)
		if p.QuoteEventAt > 0 {
			ui.Text(c, lang.F("报价时间：%s", time.UnixMilli(p.QuoteEventAt).Local().Format("2006-01-02 15:04:05"))).FontSize(11).TextColor(t.TextMuted)
		}
	}
}
func v3PermissionPackageRow(c *ui.Context, t *ui.Theme, k palette, p v3feed.PermissionPackage) {
	name := p.Name
	if name == "" {
		name = p.Key
	}
	ui.Text(c, name).FontSize(12).TextColor(k.text).MaxWidth(420)
	if p.StartAt != "" || p.EndAt != "" {
		from, to := formatHubDate(p.StartAt), formatHubDate(p.EndAt)
		if from == "" {
			from = lang.T("未知")
		}
		if to == "" {
			to = lang.T("未知")
		}
		ui.Text(c, lang.F("有效期：%s 至 %s", from, to)).FontSize(11).TextColor(t.TextMuted).MaxWidth(420)
	}
	if p.Description != "" {
		ui.Text(c, p.Description).FontSize(11).TextColor(t.TextMuted).MaxWidth(420)
	}
}
