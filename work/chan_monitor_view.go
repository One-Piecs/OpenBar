package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"candle/lang"
	"candle/market"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) watchChanMonitor(t *ui.Theme, k palette, onPress func(bool)) {
	chanCard(k, func() {
		ui.Text(lang.T("CHAN 自选监测")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
		syms := chanWatchSymbols(a.watchedSymbols())
		key := a.chanMonitorKey(syms)
		m := a.currentChanMonitor(syms)
		if m == nil {
			ui.Button(lang.T("启动自选监测")).Key("chan-monitor-start").Disabled(a.replay.active || len(syms) == 0).OnPress(onPress).OnClick(func() {
				m = &chanWatchMonitor{Key: key, Interval: a.interval, Scope: &market.ChartEndpointScope{}}
				a.chanMonitor = m
				a.tickChanMonitor()
				a.refreshAnalysisUI()
			})
			return
		}
		ui.Button(lang.T("停止自选监测")).Key("chan-monitor-stop").OnPress(onPress).OnClick(func() {
			a.stopChanMonitor()
			a.refreshAnalysisUI()
		})
		notice := lang.T("开启事件通知")
		if m.Notices {
			notice = lang.T("关闭事件通知")
		}
		ui.Button(notice).Key("chan-monitor-notices").OnPress(onPress).OnClick(func() {
			m.Notices = !m.Notices
			a.refreshAnalysisUI()
		})
		ui.Text(lang.F("当前自选前%d个 · %s · 每轮至少间隔60秒", len(syms), m.Interval)).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		ui.Text(lang.T("独立新笔观察；关闭价位窗或切换行情口径即停止。不补发历史通知。")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		if m.Busy {
			ui.Text(lang.T("正在扫描自选")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
		for _, row := range m.Rows {
			label := map[string]string{"ready": "已更新", "unavailable": "数据不可用", "stale": "数据过期", "error": "请求失败"}[row.Status]
			dir := map[string]string{"long": "多头", "short": "空头", "neutral": "方向待明"}[row.Direction]
			ui.Text(a.orderBookSymbolName(row.Symbol)+" · "+lang.T(label)).Style(s.FontSize(11.5), s.TextColor(k.text))
			if row.Status == "ready" {
				ui.Text(lang.T(dir)+" · "+a.priceText(row.Symbol, row.Price)+" · "+chanValidationTimestamp(row.AsOf)).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
				for _, p := range row.Plans {
					if p.valid() {
						ui.Text(chanReadableSide(p.Side)+" · "+lang.T(chanForecastSnapshotStatus(p.Status))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
					}
				}
			}
		}

	})
}

func chanReadableSide(side string) string {
	switch side {
	case "long":
		return lang.T("做多")
	case "short":
		return lang.T("做空")
	default:
		return lang.T("方向待明")
	}
}

// currentChanMonitor is called by the visible controls and the independent
// dock frame driver. The selected workspace page is deliberately irrelevant.
func (a *application) currentChanMonitor(syms []string) *chanWatchMonitor {
	m := a.chanMonitor
	if m != nil && (!a.set.ChanPricePane || a.replay.active || !a.hasVisibleChanIndicator() || m.Key != a.chanMonitorKey(syms) || !m.Scope.Current()) {
		a.stopChanMonitor()
		return nil
	}
	return m
}

func (a *application) tickChanMonitor() {
	c := a.chartContext
	syms := chanWatchSymbols(a.watchedSymbols())
	m := a.currentChanMonitor(syms)
	if m == nil {
		return
	}
	if m.Busy {
		return
	}
	if wait := time.Until(m.Next); wait > 0 {
		if c != nil {
			c.After(wait, func() {
				if a.chanMonitor == m {
					a.tickChanMonitor()
				}
			})
		}
		return
	}
	requests := a.chanMonitorRequests(syms, m)
	previous := slices.Clone(m.Rows)
	ctx, cancel := context.WithCancel(context.Background())
	m.Cancel, m.Busy = cancel, true
	clock := a.clock
	a.spawn(func() {
		defer cancel()
		rows := make([]chanWatchRow, 0, len(requests))
		for _, req := range requests {
			if ctx.Err() != nil {
				return
			}
			var prev chanWatchRow
			for _, r := range previous {
				if r.Symbol == req.Context.Symbol {
					prev = r
					break
				}
			}
			rows = append(rows, loadChanMonitor(ctx, req, prev, clock))
		}
		a.post(func() {
			if a.chanMonitor != m {
				return
			}
			if !a.set.ChanPricePane || a.replay.active || !a.hasVisibleChanIndicator() || m.Key != a.chanMonitorKey(chanWatchSymbols(a.watchedSymbols())) || !m.Scope.Current() {
				a.stopChanMonitor()
				return
			}
			m.Rows, m.Busy, m.Next = rows, false, time.Now().Add(chanMonitorPoll)
			m.Cancel = nil
			a.tickChanMonitor()
			a.refreshAnalysisUI()
			if !m.Notices {
				return
			}
			for _, row := range rows {
				for _, e := range row.Events {
					label := lang.T("已触发")
					if e.Kind == "target1" {
						label = lang.T("第一止盈已到")
					} else if e.Kind == "ended" {
						label = lang.T(chanForecastSnapshotReason(e.Reason))
					}
					msg := fmt.Sprintf("%s · %s · %s", a.tickerName(row.Symbol), m.Interval, label)
					a.notify(msg, "")
					a.notifyDesktop(lang.T("CHAN 自选预判通知"), msg)
				}
			}
		})
	})
}
