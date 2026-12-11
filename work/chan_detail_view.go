package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/chanlun"
	"candle/lang"
	"candle/market"
)

func chanCard(c *ui.Context, k palette, body func()) { analysisCard(c, k, body) }


func chanBadge(c *ui.Context, text string, fg, bg ui.Color) { analysisBadge(c, text, fg, bg) }


func chanMetricTile(c *ui.Context, t *ui.Theme, k palette, label, value string, valColor, borderColor ui.Color) {
	ui.Column(c).MinWidth(0).Padding(7, 9).Gap(2).Radius(6).Background(k.bg).Border(1, borderColor).Children(func() {
		ui.Text(c, label).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, value).FontSize(12.5).FontWeight(600).FontFeatures("tnum").TextColor(valColor).SingleLine()
	})
}

func chanDivider(c *ui.Context, k palette) {
	ui.Box(c).FillWidth().Height(1).Background(k.line)
}

func (a *application) watchChanDetail(c *ui.Context, t *ui.Theme, k palette, hasStats bool) bool {
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != "chan" || ind.Hidden {
			continue
		}
		series := a.seriesFor(ind)
		bias := series.bias
		fresh := a.chanDataFresh()
		forecast := series.forecast

		col := ui.Column(c.Key("watch-detail-chan")).FillWidth().Padding(10, 14, 10, 14).Gap(10)
		if hasStats {
			col.BorderWidth(1, 0, 0, 0).BorderColor(k.line)
		}
		col.Children(func() {
			switch a.chanWorkspacePage.normalized() {
			case chanWorkspaceStructure:
				a.watchChanAdvancedWorkspace(c,t,k,ind,series)
				ui.Text(c,lang.T("旧结构评分及情景 · Legacy")).FontSize(11).TextColor(t.TextMuted)
				a.watchChanBiasCard(c,t,k,bias)
				a.watchChanCenterCard(c,t,k,series.structure)
				a.watchChanLinkedPeriods(c,t,k,series,ind)
				a.watchChanStructureHistory(c,t,k,series)
				a.watchChanScenarios(c,t,k,series)
			case chanWorkspaceTracking:
				ui.Text(c,lang.T("跟踪模型：Legacy")).FontSize(11).TextColor(t.TextMuted)
				chanCard(c,k,func(){
					ui.Text(c,lang.T("预判跟踪")).FontSize(12).FontWeight(600).TextColor(k.text)
					a.watchChanForecastHistory(c,t,k,series)
					a.watchChanForecastJournal(c,t,k,series)
					a.watchChanDirection(c,t,k,series)
				})
				a.watchChanMonitor(c,t,k)
			case chanWorkspaceResearch:
				ui.Text(c,lang.T("验证与校准：Legacy")).FontSize(11).TextColor(t.TextMuted)
				a.watchChanValidation(c,t,k,series,ind)
				if series.planReady {
					a.watchChanCalibrationCard(c,t,k,series.calibration)
				} else {
					chanCard(c,k,func(){
						ui.Text(c,lang.T("历史校准")).FontSize(12).FontWeight(600).TextColor(k.text)
						ui.Text(c,lang.T("正在计算计划")).FontSize(10.5).TextColor(t.TextMuted)
					})
				}
			default:
			ui.Text(c,lang.T("预判/计划/评分 · Legacy")).FontSize(11).TextColor(t.TextMuted)
			// Subordinate section header + compact mode switch (预判 | 计划).
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, lang.T("缠论分析")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
				ui.Box(c).Grow(1)
				ui.Row(c).Shrink(0).Padding(2).Radius(6).Background(k.field).Border(1, k.line).Gap(2).Children(func() {
					for _, mode := range []struct {
						plan  bool
						key   string
						label string
					}{{false, "chan-detail-forecast", "预判"}, {true, "chan-detail-plan", "计划"}} {
						selected := a.chanShowPlan == mode.plan
						btn := ui.ButtonBase(c.Key(mode.key)).Height(22).Padding(0, 10).Radius(4).Cursor(ui.CursorPointer).Label(lang.T(mode.label))
						col, weight := t.TextMuted, 500
						switch {
						case selected:
							btn.Background(k.bg).Border(1, k.line)
							col, weight = k.text, 600
						case btn.Hovered():
							btn.Background(k.hover)
							col = k.text
						}
						if btn.Children(func() { ui.Text(c, lang.T(mode.label)).FontSize(11).FontWeight(weight).TextColor(col).SingleLine() }).Clicked() {
							a.chanShowPlan = mode.plan
						}
					}
				})
			})

			// Card 1: Forward forecast OR frozen trade plan.
			chanCard(c, k, func() {
				if a.set.Chart.Type == "renko" {
					ui.Text(c, lang.T("砖形图暂不显示缠论结构线，方案仍按原始K线计算。")).FontSize(10.5).TextColor(t.TextMuted)
				}
				if !a.chanShowPlan {
					a.watchChanForecastCard(c, t, k, forecast, fresh, series)
				} else {
					a.watchChanPlanCard(c, t, k, series)
				}
			})

			// Overview keeps current judgment, levels and confluence first.
			a.watchChanConfluenceCard(c,t,k,series)
			a.watchChanBiasCard(c,t,k,bias)
			}

		})
		return true
	}
	return false
}

func (a *application) watchChanForecastCard(c *ui.Context, t *ui.Theme, k palette, forecast chanForecast, fresh bool, series *series) {
	judgment := a.chanCurrentJudgment(series)
	regimeText := chanForecastRegimeText(judgment.Regime)
	regimeFG, regimeBG := t.TextMuted, k.bg
	if judgment.Regime.Status == "ready" {
		switch judgment.Regime.State {
		case "trend":
			switch judgment.Regime.Direction {
			case "long":
				regimeFG, regimeBG = k.upInk, k.up.Alpha(0.14)
			case "short":
				regimeFG, regimeBG = k.downInk, k.down.Alpha(0.14)
			}
		case "volatile":
			regimeFG, regimeBG = k.amber, k.amber.Alpha(0.16)
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, lang.T("后续走势预判")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
		ui.Box(c).Grow(1)
		chanBadge(c, regimeText, regimeFG, regimeBG)
	})

	selectedTitle, higherTitle := chanForecastTitleParts(judgment, fresh)
	if fresh && judgment.ModelVersion == "" {
		selectedTitle = lang.T("正在核对当前周期")
	}
	titleColor := k.text
	if fresh && judgment.Status == "ready" {
		switch judgment.Direction {
		case "long":
			titleColor = k.upInk
		case "short":
			titleColor = k.downInk
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, selectedTitle).FontSize(15.5).FontWeight(700).TextColor(titleColor).SingleLine().Shrink(1).MinWidth(0)
		if higherTitle != "" {
			hFG, hBG := t.TextMuted, k.bg
			switch judgment.Timeframe.HigherDirection {
			case "long":
				hFG, hBG = k.upInk, k.up.Alpha(0.14)
			case "short":
				hFG, hBG = k.downInk, k.down.Alpha(0.14)
			}
			chanBadge(c, higherTitle, hFG, hBG)
		}
	})

	if !fresh || judgment.ModelVersion != "" {
		ui.Text(c, chanForecastSummary(judgment, fresh)).FontSize(11.5).TextColor(t.TextMuted)
	}
	ui.Text(c, lang.T("收盘K线自动生成与跟踪；多空切换仅用于查看")).FontSize(10.5).TextColor(t.TextMuted)
	snapshot := series.forecastSnapshot
	if series.forecastSnapshotKey != "" {
		ui.Text(c, lang.T("当前方案（价位已冻结）")).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
		ui.Text(c,lang.F("发布时判断：%s",chanForecastTitle(snapshot.Forecast,true))).FontSize(10.5).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			chanBadge(c, lang.T(chanForecastSnapshotStatus(snapshot.Status)), k.accent, k.accent.Alpha(0.14))
			if !fresh && !snapshot.terminal() {
				chanBadge(c,lang.T("行情待核对 · 跟踪暂停"),k.amber,k.amber.Alpha(0.16))
			}
			if snapshot.FirstTarget && !snapshot.terminal() {
				chanBadge(c, lang.T("第一止盈已到"), k.upInk, k.up.Alpha(0.14))
			}
		})
		created := time.UnixMilli(snapshot.Created).In(a.set.Chart.loc()).Format("01-02 15:04:05")
		if a.replay.active {
			created = time.UnixMilli(snapshot.Forecast.LastClosedTime).In(a.set.Chart.loc()).Format("01-02 15:04:05")
			ui.Text(c, lang.F("回放基准K线 %s · 收盘K线确认状态", created)).FontSize(10.5).TextColor(t.TextMuted)
		} else {
			ui.Text(c, lang.F("方案生成于 %s · 收盘K线确认状态", created)).FontSize(10.5).TextColor(t.TextMuted)
		}
		ui.Text(c, lang.T("模型模拟状态，不代表实际订单或成交")).FontSize(10.5).TextColor(t.TextMuted)
		if snapshot.Reason != "" {
			ui.Text(c, lang.F("结束原因：%s", lang.T(chanForecastSnapshotReason(snapshot.Reason)))).FontSize(10.5).TextColor(t.TextMuted)
		}
		if snapshot.PreviousReason != "" {
			ui.Text(c, lang.F("上次方案结束：%s", lang.T(chanForecastSnapshotReason(snapshot.PreviousReason)))).FontSize(10.5).TextColor(t.TextMuted)
		}
		if snapshot.terminal() && fresh {
			if snapshot.Reason == "history-changed" || snapshot.Reason == "history-unavailable" {
				ui.Text(c, lang.T("历史数据异常，等待下一根有效收盘K线自动恢复")).FontSize(10.5).TextColor(t.TextMuted)
			} else {
				ui.Text(c, lang.T("等待有效的最新预判以生成新方案")).FontSize(10.5).TextColor(t.TextMuted)
			}
		}
	}
	if series.forecastSaveErr != "" {
		ui.Text(c, lang.T("方案存储不可用，请检查本地快照文件")).FontSize(10.5).TextColor(k.downInk)
	}
	if fresh && series.forecastSnapshotKey != "" {
		draft := judgment
		if draft.Status == "ready" && (draft.Direction == "long" || draft.Direction == "short") {
			side := draft.Long
			if draft.Direction == "short" {
				side = draft.Short
			}
			if side.Status == "ready" && validChanForecastGeometry(side) {
				ui.Text(c, lang.F("最新参考入场（动态）：%s–%s", a.priceText(a.symbol, side.ZoneLow), a.priceText(a.symbol, side.ZoneHigh))).FontSize(10.5).TextColor(t.TextMuted)
			}
		}
	}

	if fresh && forecast.Status == "ready" && forecast.Direction != "neutral" {
		if activeSide, ok := a.activeChanForecastSide(forecast); ok {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				for _, choice := range []struct {
					side  string
					key   string
					label string
				}{{"long", "chan-long", "做多"}, {"short", "chan-short", "做空"}} {
					selected := activeSide.Side == choice.side
					btn := ui.ButtonBase(c.Key(choice.key)).Grow(1).Basis(0).Height(26).Radius(6).Cursor(ui.CursorPointer).Label(lang.T(choice.label))
					col, weight := k.text, 500
					if selected {
						weight = 600
						col = ui.Hex("#ffffff")
						if choice.side == "long" {
							btn.Background(k.up)
						} else {
							btn.Background(k.down)
						}
					} else {
						btn.Background(k.bg).Border(1, k.line)
					}
					if btn.Children(func() { ui.Text(c, lang.T(choice.label)).FontSize(11.5).FontWeight(weight).TextColor(col) }).Clicked() {
						a.chanShort = choice.side == "short"
						if choice.side == "short" {
							a.chanForecastPick = -1
						} else {
							a.chanForecastPick = 1
						}
						a.chanForecastGen = a.gen
					}
				}
			})

			sideName := lang.T("做多方案")
			entryColor, entryBorder := k.upInk, k.up.Alpha(0.4)
			if activeSide.Side == "short" {
				sideName = lang.T("做空方案")
				entryColor, entryBorder = k.downInk, k.down.Alpha(0.4)
			}
			kindText := chanForecastKindText(activeSide)
			if activeSide.Side != forecast.Direction {
				kindText += " · " + lang.T("备选")
			}
			ui.Text(c, fmt.Sprintf("%s · %s", sideName, kindText)).FontSize(11.5).FontWeight(600).TextColor(k.text)

			ui.Grid(c).Columns(2).GapX(8).GapY(8).FillWidth().Children(func() {
				chanMetricTile(c, t, k, lang.T("入场区间"), fmt.Sprintf("%s – %s", a.priceText(a.symbol, activeSide.ZoneLow), a.priceText(a.symbol, activeSide.ZoneHigh)), entryColor, entryBorder)
				chanMetricTile(c, t, k, lang.T("止损价"), a.priceText(a.symbol, activeSide.InvalidationPrice), k.downInk, k.down.Alpha(0.35))
				chanMetricTile(c, t, k, chanForecastTargetLabel(0, activeSide.Targets[0].Estimated), a.priceText(a.symbol, activeSide.Targets[0].Price), k.upInk, k.line)
				chanMetricTile(c, t, k, chanForecastTargetLabel(1, activeSide.Targets[1].Estimated), a.priceText(a.symbol, activeSide.Targets[1].Price), k.upInk, k.line)
			})

			ui.Column(c).FillWidth().Padding(6, 8).Radius(6).Background(k.bg).Border(1, k.line).Children(func() {
				ui.Text(c, chanForecastConditionText(activeSide, func(v float64) string { return a.priceText(a.symbol, v) })).FontSize(11).TextColor(t.TextMuted)
			})
		}
	} else if fresh && forecast.Status == "ready" {
		supLabel, supVal := lang.T("参考支撑"), "—"
		if forecast.Support != nil {
			if forecast.Support.Estimated {
				supLabel = lang.T("参考支撑（估算）")
			}
			supVal = a.priceText(a.symbol, forecast.Support.Price)
		}
		resLabel, resVal := lang.T("参考阻力"), "—"
		if forecast.Resistance != nil {
			if forecast.Resistance.Estimated {
				resLabel = lang.T("参考阻力（估算）")
			}
			resVal = a.priceText(a.symbol, forecast.Resistance.Price)
		}
		ui.Grid(c).Columns(2).GapX(8).FillWidth().Children(func() {
			chanMetricTile(c, t, k, supLabel, supVal, k.upInk, k.up.Alpha(0.35))
			chanMetricTile(c, t, k, resLabel, resVal, k.amber, k.amber.Alpha(0.35))
		})
	}

	chanDivider(c, k)
	formatBarTime := func(ts int64) string {
		if ts <= 0 {
			return "—"
		}
		return time.UnixMilli(ts).In(a.set.Chart.loc()).Format("01-02 15:04")
	}
	refPrice := "—"
	if forecast.HasReference {
		refPrice = a.priceText(a.symbol, forecast.ReferencePrice)
	}
	ui.Grid(c).Columns(3).GapX(6).FillWidth().Children(func() {
		for _, item := range [][2]string{
			{lang.T("基准价格"), refPrice},
			{lang.T("基准K线"), formatBarTime(forecast.ReferenceTime)},
			{lang.T("结构时间"), formatBarTime(forecast.StructureAsOf)},
		} {
			ui.Column(c).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, item[0]).FontSize(10).TextColor(t.TextMuted).SingleLine()
				ui.Text(c, item[1]).FontSize(11).FontFeatures("tnum").TextColor(k.text).SingleLine()
			})
		}
	})
	if forecast.Regime.Status == "ready" {
		ui.Text(c, fmt.Sprintf("ADX %.1f · ATR%% %.2f%%", forecast.Regime.ADX, forecast.Regime.ATRPct)).FontSize(10.5).FontFeatures("tnum").TextColor(t.TextMuted)
	}
	if fresh && forecast.Status == "ready" {
		ui.Text(c, lang.T("以上为参考价位；止盈不保证到达，工具不会自动下单。")).FontSize(10.5).TextColor(t.TextMuted)
		if forecast.Context.Market == "cn" {
			ui.Text(c, lang.T("A股做空方案用于看空或减仓参考。")).FontSize(10.5).TextColor(t.TextMuted)
		}
	}
}

func (a *application) watchChanPlanCard(c *ui.Context, t *ui.Theme, k palette, series *series) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, lang.T("多空交易计划")).FontSize(12).FontWeight(600).TextColor(k.text)
		ui.Box(c).Grow(1)
		if series.planReady {
			side := 0
			if a.chanShort {
				side = 1
			}
			plan := series.plans[side]
			statusKey := map[string]string{"waiting": "未触发", "triggered": "已触发", "invalidated": "已失效", "target": "目标已到"}[plan.Status]
			if statusKey != "" {
				fg, bg := t.TextMuted, k.bg
				switch plan.Status {
				case "waiting":
					fg, bg = k.amber, k.amber.Alpha(0.16)
				case "triggered":
					fg, bg = k.accent, k.accent.Alpha(0.16)
				case "invalidated":
					fg, bg = k.downInk, k.down.Alpha(0.14)
				case "target":
					fg, bg = k.upInk, k.up.Alpha(0.14)
				}
				chanBadge(c, lang.T(statusKey), fg, bg)
			}
		}
	})

	ui.Text(c, lang.T("历史计划自动跟踪，不表示当前持仓或新的入场信号")).FontSize(10.5).TextColor(t.TextMuted)
	if !a.chanDataFresh() {
		ui.Text(c, lang.T("数据待更新 · 暂不提供新预判")).FontSize(11.5).TextColor(t.TextMuted)
		return
	}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		for _, choice := range []struct {
			short bool
			key   string
			label string
		}{{false, "chan-long", "做多"}, {true, "chan-short", "做空"}} {
			selected := a.chanShort == choice.short
			btn := ui.ButtonBase(c.Key(choice.key)).Grow(1).Basis(0).Height(26).Radius(6).Cursor(ui.CursorPointer).Label(lang.T(choice.label))
			col, weight := k.text, 500
			if selected {
				weight = 600
				col = ui.Hex("#ffffff")
				if choice.short {
					btn.Background(k.down)
				} else {
					btn.Background(k.up)
				}
			} else {
				btn.Background(k.bg).Border(1, k.line)
			}
			if btn.Children(func() { ui.Text(c, lang.T(choice.label)).FontSize(11.5).FontWeight(weight).TextColor(col) }).Clicked() {
				a.chanShort = choice.short
			}
		}
	})

	if !series.planReady {
		ui.Text(c, lang.T("正在计算计划")).FontSize(11.5).TextColor(t.TextMuted)
		return
	}
	side := 0
	if a.chanShort {
		side = 1
	}
	plan := series.plans[side]
	watchChanPlanDecision(c,t,k,series)
	entryColor, entryBorder := k.upInk, k.up.Alpha(0.4)
	if a.chanShort {
		entryColor, entryBorder = k.downInk, k.down.Alpha(0.4)
	}
	ui.Grid(c).Columns(2).GapX(8).GapY(8).FillWidth().Children(func() {
		chanMetricTile(c, t, k, lang.T("入场区间"), fmt.Sprintf("%s – %s", a.priceText(a.symbol, plan.EntryLow), a.priceText(a.symbol, plan.EntryHigh)), entryColor, entryBorder)
		chanMetricTile(c, t, k, lang.T("止损价"), a.priceText(a.symbol, plan.Stop), k.downInk, k.down.Alpha(0.35))
		chanMetricTile(c, t, k, lang.T("第一止盈"), a.priceText(a.symbol, plan.Target1), k.upInk, k.line)
		chanMetricTile(c, t, k, lang.T("第二止盈"), a.priceText(a.symbol, plan.Target2), k.upInk, k.line)
	})
}

func (a *application) watchChanConfluenceCard(c *ui.Context, t *ui.Theme, k palette, series *series) {
	chanCard(c, k, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, lang.T("综合判断")).FontSize(12).FontWeight(600).TextColor(k.text)
			ui.Box(c).Grow(1)
			chanBadge(c, lang.T("辅助参考"), t.TextMuted, k.bg)
		})

		evidence := series.evidence
		ui.Grid(c).Columns(2).GapX(8).GapY(8).FillWidth().Children(func() {
			// Tile 1: MACD
			ui.Column(c).MinWidth(0).Padding(7, 9).Gap(2).Radius(6).Background(k.bg).Border(1, k.line).Children(func() {
				ui.Text(c, "MACD").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				if evidence.MACDReady {
					dirText, dirCol := lang.T("中性"), k.text
					if evidence.MACDDirection > 0 {
						dirText, dirCol = lang.T("偏多"), k.upInk
					} else if evidence.MACDDirection < 0 {
						dirText, dirCol = lang.T("偏空"), k.downInk
					}
					momentum := lang.T("动能平稳")
					if evidence.MACDMomentum > 0 {
						momentum = lang.T("动能增强")
					} else if evidence.MACDMomentum < 0 {
						momentum = lang.T("动能减弱")
					}
					ui.Text(c, dirText).FontSize(12.5).FontWeight(600).TextColor(dirCol).SingleLine()
					ui.Text(c, momentum).FontSize(10).TextColor(t.TextMuted).SingleLine()
				} else {
					ui.Text(c, lang.T("样本不足")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})

			// Tile 2: Relative Volume
			ui.Column(c).MinWidth(0).Padding(7, 9).Gap(2).Radius(6).Background(k.bg).Border(1, k.line).Children(func() {
				ui.Text(c, lang.T("成交量")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				if evidence.VolumeReady {
					volCol := k.text
					if evidence.VolumeRatio >= 1.2 {
						volCol = k.upInk
					}
					ui.Text(c, fmt.Sprintf("%.2f×", evidence.VolumeRatio)).FontSize(12.5).FontWeight(600).FontFeatures("tnum").TextColor(volCol).SingleLine()
				} else {
					ui.Text(c, lang.T("样本不足")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})

			// Tile 3: Higher Timeframe
			ui.Column(c).MinWidth(0).Padding(7, 9).Gap(2).Radius(6).Background(k.bg).Border(1, k.line).Children(func() {
				ui.Text(c, lang.T("更大周期")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				h := series.higher
				judgment := a.chanCurrentJudgment(series)
				tf := judgment.Timeframe
				if judgment.ModelVersion == "" {
					h = chanHigher{}
				}
				ready := a.chanDataFresh() && judgment.ModelVersion != "" && tf.Status != "" && tf.Status != "unavailable" && tf.HigherAsOf > 0 && tf.HigherAsOf == h.AsOf && tf.HigherInterval == h.Interval && h.Status == "ready"
				if ready {
					dirText, dirCol := lang.T("中性"), k.text
					if h.Direction > 0 {
						dirText, dirCol = lang.T("偏多"), k.upInk
					} else if h.Direction < 0 {
						dirText, dirCol = lang.T("偏空"), k.downInk
					}
					ui.Text(c, fmt.Sprintf("%s · %s", h.Interval, dirText)).FontSize(12).FontWeight(600).TextColor(dirCol).SingleLine()
					ui.Text(c,lang.F("收盘样本 %d",h.Bars)).FontSize(10).TextColor(t.TextMuted)
				} else {
					ui.Text(c,chanHigherUnavailableLabel(h, tf, series.planBusy || judgment.ModelVersion == "", a.chanDataFresh())).FontSize(10.5).TextColor(t.TextMuted)
				}
			})

			// Tile 4: Center Breakout Flow
			ui.Column(c).MinWidth(0).Padding(7, 9).Gap(3).Radius(6).Background(k.bg).Border(1, k.line).Children(func() {
				ui.Text(c, lang.T("中枢突破")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				switch {
				case series.breakout.Found && series.flowReady && series.flow.Total > 0:
					buy := series.flow.Buy / series.flow.Total * 100
					sell := 100 - buy
					ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, lang.F("主动买 %.1f%%", buy)).FontSize(10.5).FontWeight(600).FontFeatures("tnum").TextColor(k.upInk).SingleLine()
						ui.Box(c).Grow(1)
						ui.Text(c, lang.F("主动卖 %.1f%%", sell)).FontSize(10.5).FontWeight(600).FontFeatures("tnum").TextColor(k.downInk).SingleLine()
					})
					ui.Row(c).FillWidth().Height(4).Radius(2).Clip().Gap(1).Children(func() {
						if buy > 0 {
							ui.Box(c).Grow(float32(buy)).Basis(0).FillHeight().Background(k.up)
						}
						if sell > 0 {
							ui.Box(c).Grow(float32(sell)).Basis(0).FillHeight().Background(k.down)
						}
					})
				case series.breakout.Found:
					layer := lang.T("笔中枢")
					if series.breakout.Segment {
						layer = lang.T("线段中枢")
					}
					dirText := lang.T("跌破下沿")
					if series.breakout.Up {
						dirText = lang.T("突破上沿")
					}
					ui.Text(c, fmt.Sprintf("%s%s · %s", layer, dirText, a.priceText(a.symbol, series.breakout.Boundary))).FontSize(10.5).TextColor(k.text).SingleLine()
					ui.Text(c, lang.T("暂不可用")).FontSize(10).TextColor(t.TextMuted).SingleLine()
				case market.IsListed(a.symbol) || market.IsPerp(a.symbol) || !series.planReady:
					ui.Text(c, lang.T("暂不可用")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				default:
					ui.Text(c, lang.T("近期无突破")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})
		})
	})
}

func (a *application) watchChanBiasCard(c *ui.Context, t *ui.Theme, k palette, bias chanBias) {
	chanCard(c, k, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, lang.T("多空结构倾向")).FontSize(12).FontWeight(600).TextColor(k.text)
			ui.Box(c).Grow(1)
			ui.Text(c, lang.T("结构倾向 · 非胜率")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		})
		if bias.Samples < 35 {
			ui.Text(c, lang.T("样本不足")).FontSize(11.5).TextColor(t.TextMuted)
			return
		}
		shortPct := 100 - bias.Long
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, lang.F("多方 %d%%", bias.Long)).FontSize(15).FontWeight(700).FontFeatures("tnum").TextColor(k.upInk).SingleLine()
			ui.Box(c).Grow(1)
			ui.Text(c, lang.F("空方 %d%%", shortPct)).FontSize(15).FontWeight(700).FontFeatures("tnum").TextColor(k.downInk).SingleLine()
		})
		ui.Row(c).FillWidth().Height(7).Radius(3.5).Clip().Gap(2).Children(func() {
			if bias.Long > 0 {
				ui.Box(c).Grow(float32(bias.Long)).Basis(0).FillHeight().Background(k.up)
			}
			if shortPct > 0 {
				ui.Box(c).Grow(float32(shortPct)).Basis(0).FillHeight().Background(k.down)
			}
		})
		ui.Grid(c).Columns(2).GapX(8).GapY(6).FillWidth().Children(func() {
			for j, name := range []string{"中枢位置", "线段方向", "最近笔", "MACD动量"} {
				score := bias.Factors[j]
				col := t.TextMuted
				if score > 0 {
					col = k.upInk
				} else if score < 0 {
					col = k.downInk
				}
				ui.Row(c).MinWidth(0).Padding(6, 8).Radius(6).Background(k.bg).Border(1, k.line).AlignItems(ui.Center).Children(func() {
					ui.Text(c, lang.T(name)).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Box(c).Grow(1)
					ui.Text(c, fmt.Sprintf("%+d", score)).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(col).SingleLine()
				})
			}
		})
	})
}

func (a *application) watchChanCenterCard(c *ui.Context, t *ui.Theme, k palette, chart chanChart) {
	chanCard(c, k, func() {
		ui.Text(c, lang.T("最近线段中枢")).FontSize(12).FontWeight(600).TextColor(k.text)
		ui.Grid(c).Columns(3).GapX(6).FillWidth().Children(func() {
			for _, item := range []struct {
				label string
				count int
			}{
				{lang.T("有效笔"), len(chart.Pens)},
				{lang.T("线段"), len(chart.Segments)},
				{lang.T("中枢"), len(chart.SegmentZones)},
			} {
				chanMetricTile(c, t, k, item.label, strconv.Itoa(item.count), k.text, k.line)
			}
		})
		if len(chart.SegmentZones) > 0 {
			zone := chart.SegmentZones[len(chart.SegmentZones)-1]
			ui.Grid(c).Columns(2).GapX(8).FillWidth().Children(func() {
				chanMetricTile(c, t, k, lang.T("上沿 ZG"), a.priceText(a.symbol, zone.High), k.amber, k.amber.Alpha(0.32))
				chanMetricTile(c, t, k, lang.T("下沿 ZD"), a.priceText(a.symbol, zone.Low), k.amber, k.amber.Alpha(0.32))
			})
		}
	})
}

func (a *application) watchChanCalibrationCard(c *ui.Context, t *ui.Theme, k palette, samples chanCalibration) {
	chanCard(c, k, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, lang.T("相似样本结果")).FontSize(12).FontWeight(600).TextColor(k.text)
			ui.Box(c).Grow(1)
			chanBadge(c, fmt.Sprintf("n = %d", samples.Samples), t.TextMuted, k.bg)
		})
		if samples.Samples > 0 {
			upPct := 100 * float64(samples.Up) / float64(samples.Samples)
			flatPct := 100 * float64(samples.Flat) / float64(samples.Samples)
			downPct := 100 * float64(samples.Down) / float64(samples.Samples)
			ui.Row(c).FillWidth().Height(7).Radius(3.5).Clip().Gap(2).Children(func() {
				if samples.Up > 0 {
					ui.Box(c).Grow(float32(samples.Up)).Basis(0).FillHeight().Background(k.up)
				}
				if samples.Flat > 0 {
					ui.Box(c).Grow(float32(samples.Flat)).Basis(0).FillHeight().Background(k.muted.Alpha(0.55))
				}
				if samples.Down > 0 {
					ui.Box(c).Grow(float32(samples.Down)).Basis(0).FillHeight().Background(k.down)
				}
			})
			ui.Grid(c).Columns(3).GapX(6).FillWidth().Children(func() {
				chanMetricTile(c, t, k, lang.T("上涨"), fmt.Sprintf("%.1f%%", upPct), k.upInk, k.line)
				chanMetricTile(c, t, k, lang.T("横盘"), fmt.Sprintf("%.1f%%", flatPct), t.TextMuted, k.line)
				chanMetricTile(c, t, k, lang.T("下跌"), fmt.Sprintf("%.1f%%", downPct), k.downInk, k.line)
			})
		}
		if samples.Samples > 0 {
			lo,hi:=chanlun.Wilson95(samples.Up,samples.Samples)
			ui.Text(c,fmt.Sprintf("%s %.1f%% – %.1f%%",lang.T("上涨频率95% Wilson区间"),100*lo,100*hi)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c,lang.T("历史频率区间，不代表未来概率。")).FontSize(10.5).TextColor(t.TextMuted)
		}
		if samples.Samples < 20 {
			ui.Column(c).FillWidth().Padding(5, 8).Radius(6).Background(k.amber.Alpha(0.12)).Border(1, k.amber.Alpha(0.3)).Children(func() {
				ui.Text(c, lang.T("样本不足20，仅供观察")).FontSize(11).TextColor(k.amber)
			})
		}
	})
}

// Tracking page reuses the original immutable forecast history.
func (a *application) watchChanForecastHistory(c *ui.Context,t *ui.Theme,k palette,series *series){
	if len(series.forecastHistory) > 0 {
		if ui.Button(c.Key("chan-forecast-history"), lang.F("方案历史（%d）", len(series.forecastHistory))).Clicked() {
			series.forecastHistoryOpen = !series.forecastHistoryOpen
		}
		if series.forecastHistoryOpen {
			for i := len(series.forecastHistory) - 1; i >= 0; i-- {
				record := series.forecastHistory[i]
				side := record.selectedSide()
				created := time.UnixMilli(record.Created).In(a.set.Chart.loc()).Format("01-02 15:04")
				ui.Text(c, lang.F("生成 %s · %s · %s", created, lang.T(chanForecastSnapshotStatus(record.Status)), lang.T(chanForecastSnapshotReason(record.Reason)))).FontSize(10.5).TextColor(t.TextMuted)
				ui.Text(c, lang.F("入场 %s–%s · 止损 %s · 止盈 %s / %s", a.priceText(a.symbol, side.ZoneLow), a.priceText(a.symbol, side.ZoneHigh), a.priceText(a.symbol, side.InvalidationPrice), a.priceText(a.symbol, side.Targets[0].Price), a.priceText(a.symbol, side.Targets[1].Price))).FontSize(10.5).TextColor(t.TextMuted)
			}
		}
	}

}
