package main

import (
	"slices"
	"time"

	"candle/lang"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) watchChanForecastJournal(t *ui.Theme, k palette, s *series, onPress func(bool)) {
	if len(s.forecastJournal) == 0 {
		return
	}
	ui.Button(lang.F("预判事件日志（%d）", len(s.forecastJournal))).Key("chan-journal").OnPress(onPress).OnClick(func() {
		s.forecastJournalOpen = !s.forecastJournalOpen
		a.refreshAnalysisUI()
	})
	if !s.forecastJournalOpen {
		return
	}
	records := slices.Clone(s.forecastJournal)
	slices.SortStableFunc(records, func(a, b chanForecastSnapshot) int {
		if a.Created > b.Created {
			return -1
		}
		if a.Created < b.Created {
			return 1
		}
		return 0
	})
	stamp := func(ms int64) string { return time.UnixMilli(ms).In(a.set.Chart.loc()).Format("01-02 15:04:05") }
	groups := chanForecastCohorts(records)
	var total, active, ended, legacy, legacyIssues int
	for _, g := range groups {
		total += g.Records
		active += g.Active
		ended += g.Terminal
		if chanLegacyJournalVersion(g.Version) {
			legacy += g.Records
			legacyIssues += g.DataGap
		}
	}
	ui.Text(lang.F("记录 %d · 跟踪中 %d · 已结束 %d", total, active, ended)).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
	ui.Text(lang.T("仅当前标的、周期和行情口径；不同模型分开统计。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	if legacy > 0 {
		ui.Button(lang.F("旧版历史记录（%d）", legacy)).Key("chan-journal-legacy").OnPress(onPress).OnClick(func() {
			s.journalLegacyOpen = !s.journalLegacyOpen
			a.refreshAnalysisUI()
		})
		ui.Text(lang.F("旧记录数据异常 %d · 缺失事件不追补", legacyIssues)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	}
	ui.Button(lang.T("详细统计")).Key("chan-journal-tech").OnPress(onPress).OnClick(func() {
		s.journalTechOpen = !s.journalTechOpen
		a.refreshAnalysisUI()
	})
	for i, g := range groups {
		if chanLegacyJournalVersion(g.Version) && !s.journalLegacyOpen {
			continue
		}
		chanDivider(k)
		ui.Text(chanStatsGroupLabel(g.Version, i+1, false)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
		ui.Text(lang.F("记录 %d · 跟踪中 %d · 已结束 %d", g.Records, g.Active, g.Terminal)).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.text))
		ui.Text(lang.F("确认 %d · 第一目标事件 %d · 第二目标 %d · 止损 %d", g.Triggered, g.Target1, g.Target2, g.Stopped)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		ui.Text(lang.F("入场前失效 %d · 数据异常 %d", g.BeforeEntry, g.DataGap)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		if s.journalTechOpen {
			ui.Text(lang.F("顺序不明 %d · 到期 %d · 错过 %d", g.Ambiguous, g.Expired, g.Missed)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			if g.Partial > 0 || g.Other > 0 {
				ui.Text(lang.F("事件不完整 %d · 其他 %d", g.Partial, g.Other)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			}
		}
	}
	ui.Text(lang.T("价格事件不是方向准确率、成交或收益。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	for _, r := range records {
		if chanLegacyJournalVersion(chanForecastCohort(r)) && !s.journalLegacyOpen {
			continue
		}
		chanDivider(k)
		side := lang.T("做多")
		if r.Side == "short" {
			side = lang.T("做空")
		}
		ui.Text(side+" · "+stamp(r.Created)+" · "+lang.T(chanForecastSnapshotStatus(r.Status))).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
		for _, e := range r.Events {
			label := ""
			switch e.Kind {
			case "condition-met":
				label = lang.T("已触发")
			case "target1":
				label = lang.T("第一止盈已到")
			case "ended":
				label = lang.T(chanForecastSnapshotReason(e.Reason))
			}
			if label == "" {
				continue
			}
			ui.Text(stamp(e.Bar.T)+" · "+label+" · "+a.priceText(a.symbol, e.Bar.C)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		a.watchChanJournalMinute(t, k, s, r, onPress)
		if r.Reason != "" && len(r.Events) == 0 {
			ui.Text(lang.T(chanForecastSnapshotReason(r.Reason))).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
	}
	ui.Text(lang.T("事件时间为确认K线标签，价格为该K线收盘价。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
}
