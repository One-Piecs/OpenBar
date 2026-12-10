package main

import (
	"fmt"
	"context"
	"slices"
	"time"

	"candle/lang"
	"github.com/egoist/mygo/ui"
)

func chanValidationStatusText(status string) string {
	switch status {
	case "invalid-input": return lang.T("输入校验失败")
	case "insufficient-history": return lang.T("历史样本不足")
	case "unverified-feed": return lang.T("行情来源未经核验")
	case "cancelled": return lang.T("验证已取消")
	case "unvalidated": return lang.T("历史研究已完成（尚未经前瞻验证）")
	default: return status
	}
}

func chanValidationIssueText(reason string) string {
	switch reason {
	case "invalid-ohlcv": return lang.T("K线 OHLCV 或时间戳无效")
	case "duplicate-time": return lang.T("K线时间戳重复")
	case "out-of-order": return lang.T("K线时间戳乱序")
	case "invalid-session-close": return lang.T("无法匹配有效交易时段或收盘时间")
	default: return reason
	}
}

func(a *application)watchChanValidation(c *ui.Context,t *ui.Theme,k palette,s *series,ind *indicator){
	chanCard(c,k,func(){
		ui.Text(c,lang.T("CHAN 专项验证")).FontSize(12).FontWeight(600).TextColor(k.text)
		if s.validationBusy{ui.Text(c,lang.T("正在计算历史验证")).FontSize(10.5).TextColor(t.TextMuted);return}
		if ui.Button(c.Key("chan-validation-run"),lang.T("运行三段历史验证")).Clicked()&&a.chanDataFresh(){
			bars:=a.chanClosedInput()
			if len(bars)>chanValidationMaxBars{bars=bars[len(bars)-chanValidationMaxBars:]}
			if len(bars)>0{
				input:=slices.Clone(bars)
				scope,source,basis:=a.chanMarketIdentity()
				ctx:=chanForecastContext{Market:analysisMarketOf(a.symbol),Symbol:a.symbol,Interval:a.interval,Source:source,Adjustment:basis}
				session:=analysisSessionTag(a,a.symbol)
				old:=ind.Params[0]!=0
				cell,id,gen,replayGen:=a.cell,ind.ID,a.gen,a.analysisReplayGen
				minuteFeed:=a.chanMinuteFeed(ctx)
				higherFeed:=a.chanListedHigherFeed(ctx.Symbol,ctx.Adjustment)
				epoch:=cell.marketSource
				work:=a.chanWorkContext()
				s.validationBusy=true
				s.validationDetailsOpen=false
				a.spawn(func(){
					loader:=chanMinuteLoader{ctx:work,feed:minuteFeed,context:ctx,session:session,remaining:12}
										higher:=chanValidationHigherInput{Interval:chanHigherInterval(ctx.Market,ctx.Symbol,ctx.Interval)}
					if higherFeed!=nil&&higher.Interval!=""{
						cut:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:input[len(input)-1]},ctx.Interval)
						request,cancel:=context.WithTimeout(work,12*time.Second)
						rows,err:=higherFeed.Klines(request,ctx.Symbol,higher.Interval,cut,1000)
						cancel()
						if err==nil{higher.Rows=rows;higher.Method="pinned-hub-history"}
					}
					r:=buildChanValidationContext(work,input,ctx,session,old,higher,loader.review)
					a.post(func(){a.on(cell,func(){
						s.validationBusy=false
						currentScope,_,_:=a.chanMarketIdentity()
						if work.Err()!=nil||cell.gen!=gen||cell.analysisReplayGen!=replayGen||cell.series[id]!=s||currentScope!=scope||cell.marketSource!=epoch||analysisSessionTag(a,a.symbol)!=session{return}
						s.validation=&r
					})})
				})
			}
		}
		r:=s.validation
		if r==nil{return}
		_,source,basis:=a.chanMarketIdentity()
		if r.Context.Symbol!=a.symbol||r.Context.Interval!=a.interval||r.Old!=(ind.Params[0]!=0)||r.Context.Source!=source||r.Context.Adjustment!=basis||r.Session!=analysisSessionTag(a,a.symbol){return}
		ui.Text(c,fmt.Sprintf("%s · %s · %d K",r.Context.Symbol,r.Context.Interval,r.Count)).FontSize(10.5).TextColor(t.TextMuted)
		statusColor := t.TextMuted
		if r.Status != "unvalidated" { statusColor = k.amber }
		ui.Text(c,chanValidationStatusText(r.Status)).FontSize(11).FontWeight(600).TextColor(statusColor)
		if r.Count > 0 {
			ui.Text(c,chanValidationTimestamp(r.First)+" – "+chanValidationTimestamp(r.Last)).FontSize(10.5).TextColor(t.TextMuted)
		}
		if issue := r.InputIssue; issue != nil {
			ui.Text(c,chanValidationIssueText(issue.Reason)).FontSize(10.5).TextColor(k.amber)
			ui.Text(c,lang.F("第 %d 根 · %s",issue.Row,chanValidationTimestamp(issue.Bar.T))).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,lang.F("交易时段 %s · 行情源 %s",r.Session,r.Context.Source)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,fmt.Sprintf("O %g · H %g · L %g · C %g · V %g",issue.Bar.O,issue.Bar.H,issue.Bar.L,issue.Bar.C,issue.Bar.V)).FontSize(10.5).TextColor(t.TextMuted)
		}
		if r.Status != "unvalidated" {
			ui.Text(c,lang.T("未生成历史验证结果，可导出诊断报告。")).FontSize(10.5).TextColor(t.TextMuted)
		}
		if r.Status == "unvalidated" {
			if r.HigherInterval != "" {
				ui.Text(c,lang.F("高周期 %s · %s · %d 根",r.HigherInterval,chanValidationHigherMethodText(r.HigherMethod),r.HigherCount)).FontSize(10.5).TextColor(t.TextMuted)
			}
			baseline, shadow, ready, unavailable := chanValidationViewSummary(r.Windows)
			ui.Text(c,lang.F("高周期可用 %d · 不可用 %d",ready,unavailable)).FontSize(10.5).TextColor(t.TextMuted)
			for _,variant:=range []struct{label string; stats chanValidationStats}{{"原模型",baseline},{"趋势影子过滤",shadow}}{
				x:=variant.stats
				ui.Text(c,lang.T(variant.label)).FontSize(11.5).FontWeight(600).TextColor(k.text)
				ui.Text(c,lang.F("候选 %d · 完成 %d · 盈利事件 %d",x.Published,x.Completed,x.Wins)).FontSize(10.5).TextColor(t.TextMuted)
				if x.Completed>0{ui.Text(c,lang.F("平均 R %.3f · 平均净收益 %.3f%%",x.MeanR,x.MeanPct)).FontSize(10.5).TextColor(t.TextMuted)}
			}
			if baseline.Completed<30||shadow.Completed<30{
				ui.Text(c,lang.T("完成样本不足30")).FontSize(10.5).TextColor(k.amber)
			}
			ui.Text(c,lang.T("各段样本需单独评估；汇总不代表实盘收益。")).FontSize(10.5).TextColor(t.TextMuted)
			details:=lang.T("展开三段验证明细")
			if s.validationDetailsOpen{details=lang.T("收起三段验证明细")}
			if ui.Button(c.Key("chan-validation-details"),details).Clicked(){s.validationDetailsOpen=!s.validationDetailsOpen}
			if s.validationDetailsOpen {
				ui.Text(c,lang.T("固定三段、40%预热、单边费用5bp及滑点3bp；分钟核对限12个母K线。")).FontSize(10.5).TextColor(t.TextMuted)
				for _,w:=range r.Windows{
					chanDivider(c,k)
					ui.Text(c,lang.F("第 %d 段 · 高周期可用 %d · 不可用 %d",w.Number,w.HigherReady,w.HigherUnavailable)).FontSize(10.5).TextColor(t.TextMuted)
					for _,variant:=range []struct{label string;rows []chanValidationOutcome}{{"原模型",w.Baseline},{"趋势影子过滤",w.Shadow}}{
						x:=summarizeChanValidation(variant.rows)
						ui.Text(c,lang.T(variant.label)).FontSize(11).TextColor(k.text)
						ui.Text(c,lang.F("候选 %d · 完成 %d · 盈利事件 %d",x.Published,x.Completed,x.Wins)).FontSize(10.5).TextColor(t.TextMuted)
						if x.Completed>0{ui.Text(c,lang.F("平均 R %.3f · 平均净收益 %.3f%%",x.MeanR,x.MeanPct)).FontSize(10.5).TextColor(t.TextMuted)}
						if x.Completed<30{ui.Text(c,lang.T("完成样本不足30")).FontSize(10.5).TextColor(k.amber)}
					}
				}
			}
		}
		if r.Status == "unvalidated" {
			ui.Text(c,lang.T("历史固定规则研究，不是独立前瞻证据，不启用趋势过滤。")).FontSize(10.5).TextColor(t.TextMuted)
		}
		if ui.Button(c.Key("chan-validation-export"),lang.T("导出CHAN验证报告")).Clicked(){
			data,err:=buildXLSX(chanValidationSheets(*r))
			if err==nil{
				var path string
				path,err=a.saveXLSX("chan-validation-"+time.Now().Format("20060102-150405")+".xlsx",data)
				if err==nil&&path!=""{a.notify(lang.F("已导出 Excel：%s",path),"")}
			}
			if err!=nil{a.notify(lang.F("Excel 没导出上：%s",err),"")}
		}
	})
}

func chanValidationSheets(r chanValidationReport)[]xlsxSheet{
	meta:=xlsxSheet{Name:"Method",Rows:[][]any{
		{"Protocol",r.Protocol},{"Symbol",r.Context.Symbol},{"Interval",r.Context.Interval},{"Source",r.Context.Source},{"Adjustment",r.Context.Adjustment},{"Session",r.Session},{"Old pen",fmt.Sprint(r.Old)},{"Model",r.Model},{"Analysis",r.Analysis},{"Parameters",r.Parameters},{"Regime",r.Regime},{"Bars",r.Count},{"Warmup",r.Warmup},{"First UTC",chanValidationTimestamp(r.First)},{"Last UTC",chanValidationTimestamp(r.Last)},{"Input fingerprint",fmt.Sprintf("%016x",r.Hash)},{"Fee bps per side",r.Costs.FeeBPS},{"Slippage bps per side",r.Costs.SlipBPS},{"Status",r.Status},{"Higher interval",r.HigherInterval},{"Higher method",r.HigherMethod},{"Higher count",r.HigherCount},{"Higher fingerprint",fmt.Sprintf("%016x",r.HigherHash)},{"Limitations","Fixed historical folds; higher votes only with completed same-source inputs; minute resolution requires same Hub feed and full parent OHLC; max 12 requests; no portfolio P&L; not prospective evidence."},
	}}
	if issue := r.InputIssue; issue != nil {
		// Text preserves NaN/Inf from rejected OHLCV without writing invalid
		// numeric cells. The report is not a reconstructed or repaired series.
		b := issue.Bar
		meta.Rows = append(meta.Rows, []any{"Input issue",issue.Reason}, []any{"Rejected row (1-based)",issue.Row},
			[]any{"Rejected UTC",chanValidationTimestamp(b.T)}, []any{"Rejected Unix ms",fmt.Sprint(b.T)},
			[]any{"Rejected open",fmt.Sprint(b.O)}, []any{"Rejected high",fmt.Sprint(b.H)},
			[]any{"Rejected low",fmt.Sprint(b.L)}, []any{"Rejected close",fmt.Sprint(b.C)}, []any{"Rejected volume",fmt.Sprint(b.V)},
			[]any{"Previous Unix ms (0 if not recorded)",fmt.Sprint(issue.PreviousTime)})
	}
	summary:=xlsxSheet{Name:"Folds",Rows:[][]any{{"Fold","Variant","Start index","End index","Candidates","Completed","Positive net R","Mean net R","Mean net return %","Neutral","Unavailable","Higher ready","Higher unavailable"}}}
	outcomes:=xlsxSheet{Name:"Outcomes",Rows:[][]any{{"Fold","Variant","Publication index","Side","Condition index","Entry index","Exit index","Status","Entry","Exit","Net R","Net return %","Zone low","Zone high","Trigger","Stop","T1","T2","Minute status","Minute reason","Minute start UTC ms","Minute raw price"}}}
	for _,w:=range r.Windows{
		for _,v:=range []struct{name string;rows []chanValidationOutcome}{{"baseline",w.Baseline},{"trend-shadow",w.Shadow}}{
			x:=summarizeChanValidation(v.rows)
			var meanR,meanPct any
			if x.Completed>0{meanR,meanPct=x.MeanR,x.MeanPct}
			summary.Rows=append(summary.Rows,[]any{w.Number,v.name,w.Start,w.End,x.Published,x.Completed,x.Wins,meanR,meanPct,w.Neutral,w.Unavailable,w.HigherReady,w.HigherUnavailable})
			for _,o:=range v.rows{
				var entry,exit,netR,netPct any
				if o.Entry>=0{entry=o.EntryPrice}
				if o.Status=="closed"{exit,netR,netPct=o.ExitPrice,o.NetR,o.NetPct}
				p:=o.Forecast
				outcomes.Rows=append(outcomes.Rows,[]any{w.Number,v.name,o.Publication,o.Side,o.Condition,o.Entry,o.Exit,o.Status,entry,exit,netR,netPct,p.ZoneLow,p.ZoneHigh,p.TriggerPrice,p.InvalidationPrice,p.Targets[0].Price,p.Targets[1].Price,o.Minute.Status,o.Minute.Reason,o.Minute.At,o.Minute.Price})
			}
		}
	}
	return []xlsxSheet{meta,summary,outcomes}
}

func chanValidationHigherMethodText(method string) string {
	switch method {
	case "pinned-hub-history": return lang.T("同源 Hub 历史")
	case "complete-primary-aggregation": return lang.T("完整主周期聚合")
	default: return lang.T("高周期数据不可用")
	}
}

// Presentation summary only; each fold retains its own independent simulation.
// Compute means over completed outcomes, never average per-fold means equally.
func chanValidationViewSummary(windows []chanValidationWindow)(baseline,shadow chanValidationStats,ready,unavailable int){
	var baseRows,shadowRows []chanValidationOutcome
	for _,w:=range windows{
		baseRows=append(baseRows,w.Baseline...)
		shadowRows=append(shadowRows,w.Shadow...)
		ready+=w.HigherReady;unavailable+=w.HigherUnavailable
	}
	return summarizeChanValidation(baseRows),summarizeChanValidation(shadowRows),ready,unavailable
}
