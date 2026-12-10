package main

import (
	"fmt"
	"slices"
	"time"

	"candle/lang"
	"github.com/egoist/mygo/ui"
)

func(a *application) watchChanForecastJournal(c *ui.Context,t *ui.Theme,k palette,s *series){
	if len(s.forecastJournal)==0{return}
	if ui.Button(c.Key("chan-journal"),lang.F("预判事件日志（%d）",len(s.forecastJournal))).Clicked(){
		s.forecastJournalOpen=!s.forecastJournalOpen
	}
	if !s.forecastJournalOpen{return}
	records:=slices.Clone(s.forecastJournal)
	slices.SortStableFunc(records,func(a,b chanForecastSnapshot)int{
		if a.Created>b.Created{return -1};if a.Created<b.Created{return 1};return 0
	})
	stamp:=func(ms int64)string{return time.UnixMilli(ms).In(a.set.Chart.loc()).Format("01-02 15:04:05")}
	groups:=chanForecastCohorts(records)
	var total,active,ended,legacy,legacyIssues int
	for _,g:=range groups{
		total+=g.Records;active+=g.Active;ended+=g.Terminal
		if chanLegacyJournalVersion(g.Version){legacy+=g.Records;legacyIssues+=g.DataGap}
	}
	ui.Text(c,lang.F("记录 %d · 跟踪中 %d · 已结束 %d",total,active,ended)).FontSize(12).FontWeight(600).TextColor(k.text)
	ui.Text(c,lang.T("仅当前标的、周期和行情口径；不同模型分开统计。")).FontSize(10.5).TextColor(t.TextMuted)
	if legacy>0{
		if ui.Button(c.Key("chan-journal-legacy"),lang.F("旧版历史记录（%d）",legacy)).Clicked(){s.journalLegacyOpen=!s.journalLegacyOpen}
		ui.Text(c,lang.F("旧记录数据异常 %d · 缺失事件不追补",legacyIssues)).FontSize(10.5).TextColor(t.TextMuted)
	}
	if ui.Button(c.Key("chan-journal-tech"),lang.T("统计及技术详情")).Clicked(){s.journalTechOpen=!s.journalTechOpen}
	for i,g:=range groups{
		if chanLegacyJournalVersion(g.Version)&&!s.journalLegacyOpen{continue}
		chanDivider(c,k)
		ui.Text(c,chanStatsGroupLabel(g.Version,i+1,false)).FontSize(11.5).FontWeight(600).TextColor(k.text)
		ui.Text(c,lang.F("记录 %d · 跟踪中 %d · 已结束 %d",g.Records,g.Active,g.Terminal)).FontSize(11).TextColor(k.text)
		ui.Text(c,lang.F("确认 %d · 第一目标事件 %d · 第二目标 %d · 止损 %d",g.Triggered,g.Target1,g.Target2,g.Stopped)).FontSize(10.5).TextColor(t.TextMuted)
		ui.Text(c,lang.F("入场前失效 %d · 数据异常 %d",g.BeforeEntry,g.DataGap)).FontSize(10.5).TextColor(t.TextMuted)
		if s.journalTechOpen{
			ui.Text(c,g.Version).FontSize(10).TextColor(t.TextMuted)
			ui.Text(c,lang.F("记录 %d · 跟踪中 %d · 已结束 %d · 事件不完整 %d",g.Records,g.Active,g.Terminal,g.Partial)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,lang.F("顺序不明 %d · 到期 %d · 错过 %d · 入场前失效 %d · 数据异常 %d · 其他 %d",g.Ambiguous,g.Expired,g.Missed,g.BeforeEntry,g.DataGap,g.Other)).FontSize(10.5).TextColor(t.TextMuted)
		}
	}
	ui.Text(c,lang.T("价格事件不是方向准确率、成交或收益。")).FontSize(10.5).TextColor(t.TextMuted)
	for _,r:=range records{
		if chanLegacyJournalVersion(chanForecastCohort(r))&&!s.journalLegacyOpen{continue}
		chanDivider(c,k)
		side:=lang.T("做多")
		if r.Side=="short"{side=lang.T("做空")}
		ui.Text(c,side+" · "+stamp(r.Created)+" · "+lang.T(chanForecastSnapshotStatus(r.Status))).FontSize(11).FontWeight(600).TextColor(k.text)
		if s.journalTechOpen{
			if r.Audit!=nil{
				ui.Text(c,fmt.Sprintf("n=%d · %016x",r.Audit.Count,r.Audit.Hash)).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c,stamp(r.Audit.First)+" – "+stamp(r.Audit.Last)).FontSize(10).TextColor(t.TextMuted)
			}else{
				ui.Text(c,lang.T("旧记录：发布输入指纹不可用")).FontSize(10.5).TextColor(t.TextMuted)
			}
		}
		for _,e:=range r.Events{
			label:=""
			switch e.Kind{
			case "condition-met":label=lang.T("已触发")
			case "target1":label=lang.T("第一止盈已到")
			case "ended":label=lang.T(chanForecastSnapshotReason(e.Reason))
			}
			if label==""{continue}
			ui.Text(c,stamp(e.Bar.T)+" · "+label+" · "+a.priceText(a.symbol,e.Bar.C)).FontSize(10.5).TextColor(t.TextMuted)
		}
		a.watchChanJournalMinute(c,t,k,s,r)
		if r.Reason!=""&&len(r.Events)==0{
			ui.Text(c,lang.T(chanForecastSnapshotReason(r.Reason))).FontSize(10.5).TextColor(t.TextMuted)
		}
	}
	ui.Text(c,lang.T("事件时间为确认K线标签，价格为该K线收盘价。")).FontSize(10.5).TextColor(t.TextMuted)
}
