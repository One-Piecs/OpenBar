package main

import (
	"fmt"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/chanlun"
	"candle/lang"
	"candle/market"
)

func chanCard(k palette, body func()) { analysisCard(k, body) }

func chanBadge(text string, fg, bg s.Color) { analysisBadge(text, fg, bg) }

func chanMetricTile(t *ui.Theme, k palette, label, value string, valColor, borderColor s.Color) {
	ui.Column().Style(s.MinWidth(0), s.Padding(7, 9), s.Gap(2), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(borderColor)).Children(func() {
		ui.Text(label).Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
		ui.Text(value).Style(s.FontSize(12.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(valColor), s.SingleLine(true))
	})
}

func chanDivider(k palette) {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(k.line))
}

func (a *application) watchChanDetail(t *ui.Theme, k palette, hasStats bool, onPress func(bool)) bool {
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != forkChanKind || ind.Hidden {
			continue
		}
		series := a.seriesFor(ind)
		bias := series.bias
		fresh := a.chanDataFresh()
		forecast := series.forecast

		col := ui.Column().Key("watch-detail-chan").Style(s.Width(s.Fill), s.Padding(10, 14, 10, 14), s.Gap(10))
		if hasStats {
			col.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(k.line))
		}
		col.Children(func() {
			switch a.chanWorkspacePage.normalized() {
			case chanWorkspaceStructure:
				a.watchChanBiasCard(t, k, bias)
				a.watchChanCenterCard(t, k, series.structure)
				a.watchChanLinkedPeriods(t, k, series, ind, onPress)
				a.watchChanStructureHistory(t, k, series, onPress)
				a.watchChanScenarios(t, k, series, onPress)
			case chanWorkspaceTracking:
				chanCard(k, func() {
					ui.Text(lang.T("预判跟踪")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
					a.watchChanForecastHistory(t, k, series, onPress)
					a.watchChanForecastJournal(t, k, series, onPress)
					a.watchChanDirection(t, k, series, onPress)
				})
				a.watchChanMonitor(t, k, onPress)
			case chanWorkspaceResearch:
				a.watchChanValidation(t, k, series, ind, onPress)
				if series.planReady {
					a.watchChanCalibrationCard(t, k, series.calibration)
				} else {
					chanCard(k, func() {
						ui.Text(lang.T("历史校准")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
						ui.Text(lang.T("正在计算计划")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
					})
				}
			default:
				// Subordinate section header + compact mode switch (预判 | 计划).
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(lang.T("缠论分析")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(t.TextMuted), s.SingleLine(true))
					ui.Box().Style(s.Grow(1))
					ui.Row().Style(s.NoShrink(true), s.Padding(2), s.Radius(6), s.Background(k.field), s.BorderWidth(1), s.BorderColor(k.line), s.Gap(2)).Children(func() {
						for _, mode := range []struct {
							plan  bool
							key   string
							label string
						}{{false, "chan-detail-forecast", "预判"}, {true, "chan-detail-plan", "计划"}} {
							selected := a.chanShowPlan == mode.plan
							btn := ui.ButtonBase().Key(mode.key).Style(s.Height(22), s.Padding(0, 10), s.Radius(4), s.Cursor(s.CursorPointer)).Label(lang.T(mode.label))
							col, weight := t.TextMuted, 500
							switch {
							case selected:
								btn.Style(s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line))
								col, weight = k.text, 600
							default:
								btn.Style(s.Hover(s.Background(k.hover)))
							}
							btn.Children(func() {
								ui.Text(lang.T(mode.label)).Style(s.FontSize(11), s.FontWeight(s.Weight(weight)), s.TextColor(col), s.SingleLine(true))
							}).OnPress(onPress).OnClick(func() {
								a.chanShowPlan = mode.plan
								a.chanSelectionChanged()
							})
						}
					})
				})

				// Card 1: Forward forecast OR frozen trade plan.
				chanCard(k, func() {
					if a.set.Chart.Type == "renko" {
						ui.Text(lang.T("砖形图暂不显示缠论结构线，方案仍按原始K线计算。")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
					}
					if !a.chanShowPlan {
						a.watchChanForecastCard(t, k, forecast, fresh, series, onPress)
					} else {
						a.watchChanPlanCard(t, k, series, onPress)
					}
				})

				// Overview keeps current judgment, levels and confluence first.
				a.watchChanConfluenceCard(t, k, series)
				a.watchChanBiasCard(t, k, bias)
			}

		})
		return true
	}
	return false
}

func (a *application) watchChanForecastCard(t *ui.Theme, k palette, forecast chanForecast, fresh bool, series *series, onPress func(bool)) {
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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(lang.T("后续走势预判")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(t.TextMuted), s.SingleLine(true))
		ui.Box().Style(s.Grow(1))
		chanBadge(regimeText, regimeFG, regimeBG)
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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(selectedTitle).Style(s.FontSize(15.5), s.FontWeight(700), s.TextColor(titleColor), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		if higherTitle != "" {
			hFG, hBG := t.TextMuted, k.bg
			switch judgment.Timeframe.HigherDirection {
			case "long":
				hFG, hBG = k.upInk, k.up.Alpha(0.14)
			case "short":
				hFG, hBG = k.downInk, k.down.Alpha(0.14)
			}
			chanBadge(higherTitle, hFG, hBG)
		}
	})

	if !fresh || judgment.ModelVersion != "" {
		ui.Text(chanForecastSummary(judgment, fresh)).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
	}
	ui.Text(lang.T("收盘K线自动生成与跟踪；多空切换仅用于查看")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
	snapshot := series.forecastSnapshot
	if series.forecastSnapshotKey != "" {
		ui.Text(lang.T("当前方案（价位已冻结）")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(t.TextMuted))
		ui.Text(lang.F("发布时判断：%s", chanForecastTitle(snapshot.Forecast, true))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			chanBadge(lang.T(chanForecastSnapshotStatus(snapshot.Status)), k.accent, k.accent.Alpha(0.14))
			if !fresh && !snapshot.terminal() {
				chanBadge(lang.T("行情待核对 · 跟踪暂停"), k.amber, k.amber.Alpha(0.16))
			}
			if snapshot.FirstTarget && !snapshot.terminal() {
				chanBadge(lang.T("第一止盈已到"), k.upInk, k.up.Alpha(0.14))
			}
		})
		created := time.UnixMilli(snapshot.Created).In(a.set.Chart.loc()).Format("01-02 15:04:05")
		if a.replay.active {
			created = time.UnixMilli(snapshot.Forecast.LastClosedTime).In(a.set.Chart.loc()).Format("01-02 15:04:05")
			ui.Text(lang.F("回放基准K线 %s · 收盘K线确认状态", created)).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		} else {
			ui.Text(lang.F("方案生成于 %s · 收盘K线确认状态", created)).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
		ui.Text(lang.T("模型模拟状态，不代表实际订单或成交")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		if snapshot.Reason != "" {
			ui.Text(lang.F("结束原因：%s", lang.T(chanForecastSnapshotReason(snapshot.Reason)))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
		if snapshot.PreviousReason != "" {
			ui.Text(lang.F("上次方案结束：%s", lang.T(chanForecastSnapshotReason(snapshot.PreviousReason)))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
		if snapshot.terminal() && fresh {
			if snapshot.Reason == "history-changed" || snapshot.Reason == "history-unavailable" {
				ui.Text(lang.T("历史数据异常，等待下一根有效收盘K线自动恢复")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
			} else {
				ui.Text(lang.T("等待有效的最新预判以生成新方案")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
			}
		}
	}
	if series.forecastSaveErr != "" {
		ui.Text(lang.T("方案存储不可用，请检查本地快照文件")).Style(s.FontSize(10.5), s.TextColor(k.downInk))
	}
	if fresh && series.forecastSnapshotKey != "" {
		draft := judgment
		if draft.Status == "ready" && (draft.Direction == "long" || draft.Direction == "short") {
			side := draft.Long
			if draft.Direction == "short" {
				side = draft.Short
			}
			if side.Status == "ready" && validChanForecastGeometry(side) {
				ui.Text(lang.F("最新参考入场（动态）：%s–%s", a.priceText(a.symbol, side.ZoneLow), a.priceText(a.symbol, side.ZoneHigh))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
			}
		}
	}

	if fresh && forecast.Status == "ready" && forecast.Direction != "neutral" {
		if activeSide, ok := a.activeChanForecastSide(forecast); ok {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, choice := range []struct {
					side  string
					key   string
					label string
				}{{"long", "chan-long", "做多"}, {"short", "chan-short", "做空"}} {
					selected := activeSide.Side == choice.side
					btn := ui.ButtonBase().Key(choice.key).Style(s.Grow(1), s.Basis(0), s.Height(26), s.Radius(6), s.Cursor(s.CursorPointer)).Label(lang.T(choice.label))
					col, weight := k.text, 500
					if selected {
						weight = 600
						col = s.Hex("#ffffff")
						if choice.side == "long" {
							btn.Style(s.Background(k.up))
						} else {
							btn.Style(s.Background(k.down))
						}
					} else {
						btn.Style(s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line))
					}
					btn.Children(func() {
						ui.Text(lang.T(choice.label)).Style(s.FontSize(11.5), s.FontWeight(s.Weight(weight)), s.TextColor(col))
					}).OnPress(onPress).OnClick(func() {
						a.chanShort = choice.side == "short"
						if choice.side == "short" {
							a.chanForecastPick = -1
						} else {
							a.chanForecastPick = 1
						}
						a.chanForecastGen = a.gen
						a.chanSelectionChanged()
					})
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
			ui.Textf("%s · %s", sideName, kindText).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(k.text))

			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.GapY(8), s.Width(s.Fill)).Children(func() {
				chanMetricTile(t, k, lang.T("入场区间"), fmt.Sprintf("%s – %s", a.priceText(a.symbol, activeSide.ZoneLow), a.priceText(a.symbol, activeSide.ZoneHigh)), entryColor, entryBorder)
				chanMetricTile(t, k, lang.T("止损价"), a.priceText(a.symbol, activeSide.InvalidationPrice), k.downInk, k.down.Alpha(0.35))
				chanMetricTile(t, k, chanForecastTargetLabel(0, activeSide.Targets[0].Estimated), a.priceText(a.symbol, activeSide.Targets[0].Price), k.upInk, k.line)
				chanMetricTile(t, k, chanForecastTargetLabel(1, activeSide.Targets[1].Estimated), a.priceText(a.symbol, activeSide.Targets[1].Price), k.upInk, k.line)
			})

			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
				ui.Text(chanForecastConditionText(activeSide, func(v float64) string { return a.priceText(a.symbol, v) })).Style(s.FontSize(11), s.TextColor(t.TextMuted))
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
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.Width(s.Fill)).Children(func() {
			chanMetricTile(t, k, supLabel, supVal, k.upInk, k.up.Alpha(0.35))
			chanMetricTile(t, k, resLabel, resVal, k.amber, k.amber.Alpha(0.35))
		})
	}

	chanDivider(k)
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
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(6), s.Width(s.Fill)).Children(func() {
		for _, item := range [][2]string{
			{lang.T("基准价格"), refPrice},
			{lang.T("基准K线"), formatBarTime(forecast.ReferenceTime)},
			{lang.T("结构时间"), formatBarTime(forecast.StructureAsOf)},
		} {
			ui.Column().Style(s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(item[0]).Style(s.FontSize(10), s.TextColor(t.TextMuted), s.SingleLine(true))
				ui.Text(item[1]).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(k.text), s.SingleLine(true))
			})
		}
	})
	if forecast.Regime.Status == "ready" {
		ui.Textf("ADX %.1f · ATR%% %.2f%%", forecast.Regime.ADX, forecast.Regime.ATRPct).Style(s.FontSize(10.5), s.FontFeatures("tnum"), s.TextColor(t.TextMuted))
	}
	if fresh && forecast.Status == "ready" {
		ui.Text(lang.T("以上为参考价位；止盈不保证到达，工具不会自动下单。")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		if forecast.Context.Market == "cn" {
			ui.Text(lang.T("A股做空方案用于看空或减仓参考。")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
	}
}

func (a *application) watchChanPlanCard(t *ui.Theme, k palette, series *series, onPress func(bool)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(lang.T("多空交易计划")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
		ui.Box().Style(s.Grow(1))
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
				chanBadge(lang.T(statusKey), fg, bg)
			}
		}
	})

	ui.Text(lang.T("历史计划自动跟踪，不表示当前持仓或新的入场信号")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
	if !a.chanDataFresh() {
		ui.Text(lang.T("数据待更新 · 暂不提供新预判")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		for _, choice := range []struct {
			short bool
			key   string
			label string
		}{{false, "chan-long", "做多"}, {true, "chan-short", "做空"}} {
			selected := a.chanShort == choice.short
			btn := ui.ButtonBase().Key(choice.key).Style(s.Grow(1), s.Basis(0), s.Height(26), s.Radius(6), s.Cursor(s.CursorPointer)).Label(lang.T(choice.label))
			col, weight := k.text, 500
			if selected {
				weight = 600
				col = s.Hex("#ffffff")
				if choice.short {
					btn.Style(s.Background(k.down))
				} else {
					btn.Style(s.Background(k.up))
				}
			} else {
				btn.Style(s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line))
			}
			btn.Children(func() {
				ui.Text(lang.T(choice.label)).Style(s.FontSize(11.5), s.FontWeight(s.Weight(weight)), s.TextColor(col))
			}).OnPress(onPress).OnClick(func() {
				a.chanShort = choice.short
				a.chanSelectionChanged()
			})
		}
	})

	if !series.planReady {
		ui.Text(lang.T("正在计算计划")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
		return
	}
	side := 0
	if a.chanShort {
		side = 1
	}
	plan := series.plans[side]
	watchChanPlanDecision(t, k, series)
	entryColor, entryBorder := k.upInk, k.up.Alpha(0.4)
	if a.chanShort {
		entryColor, entryBorder = k.downInk, k.down.Alpha(0.4)
	}
	ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.GapY(8), s.Width(s.Fill)).Children(func() {
		chanMetricTile(t, k, lang.T("入场区间"), fmt.Sprintf("%s – %s", a.priceText(a.symbol, plan.EntryLow), a.priceText(a.symbol, plan.EntryHigh)), entryColor, entryBorder)
		chanMetricTile(t, k, lang.T("止损价"), a.priceText(a.symbol, plan.Stop), k.downInk, k.down.Alpha(0.35))
		chanMetricTile(t, k, lang.T("第一止盈"), a.priceText(a.symbol, plan.Target1), k.upInk, k.line)
		chanMetricTile(t, k, lang.T("第二止盈"), a.priceText(a.symbol, plan.Target2), k.upInk, k.line)
	})
}

func (a *application) watchChanConfluenceCard(t *ui.Theme, k palette, series *series) {
	chanCard(k, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(lang.T("综合判断")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
			ui.Box().Style(s.Grow(1))
			chanBadge(lang.T("辅助参考"), t.TextMuted, k.bg)
		})

		evidence := series.evidence
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.GapY(8), s.Width(s.Fill)).Children(func() {
			// Tile 1: MACD
			ui.Column().Style(s.MinWidth(0), s.Padding(7, 9), s.Gap(2), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
				ui.Text("MACD").Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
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
					ui.Text(dirText).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(dirCol), s.SingleLine(true))
					ui.Text(momentum).Style(s.FontSize(10), s.TextColor(t.TextMuted), s.SingleLine(true))
				} else {
					ui.Text(lang.T("样本不足")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				}
			})

			// Tile 2: Relative Volume
			ui.Column().Style(s.MinWidth(0), s.Padding(7, 9), s.Gap(2), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
				ui.Text(lang.T("成交量")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				if evidence.VolumeReady {
					volCol := k.text
					if evidence.VolumeRatio >= 1.2 {
						volCol = k.upInk
					}
					ui.Textf("%.2f×", evidence.VolumeRatio).Style(s.FontSize(12.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(volCol), s.SingleLine(true))
				} else {
					ui.Text(lang.T("样本不足")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				}
			})

			// Tile 3: Higher Timeframe
			ui.Column().Style(s.MinWidth(0), s.Padding(7, 9), s.Gap(2), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
				ui.Text(lang.T("更大周期")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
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
					ui.Textf("%s · %s", h.Interval, dirText).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(dirCol), s.SingleLine(true))
					ui.Text(lang.F("收盘样本 %d", h.Bars)).Style(s.FontSize(10), s.TextColor(t.TextMuted))
				} else {
					ui.Text(chanHigherUnavailableLabel(h, tf, series.planBusy || judgment.ModelVersion == "", a.chanDataFresh())).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
				}
			})

			// Tile 4: Center Breakout Flow
			ui.Column().Style(s.MinWidth(0), s.Padding(7, 9), s.Gap(3), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
				ui.Text(lang.T("中枢突破")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				switch {
				case series.breakout.Found && series.flowReady && series.flow.Total > 0:
					buy := series.flow.Buy / series.flow.Total * 100
					sell := 100 - buy
					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Text(lang.F("主动买 %.1f%%", buy)).Style(s.FontSize(10.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(k.upInk), s.SingleLine(true))
						ui.Box().Style(s.Grow(1))
						ui.Text(lang.F("主动卖 %.1f%%", sell)).Style(s.FontSize(10.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(k.downInk), s.SingleLine(true))
					})
					ui.Row().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
						if buy > 0 {
							ui.Box().Style(s.Grow(float32(buy)), s.Basis(0), s.Height(s.Fill), s.Background(k.up))
						}
						if sell > 0 {
							ui.Box().Style(s.Grow(float32(sell)), s.Basis(0), s.Height(s.Fill), s.Background(k.down))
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
					ui.Textf("%s%s · %s", layer, dirText, a.priceText(a.symbol, series.breakout.Boundary)).Style(s.FontSize(10.5), s.TextColor(k.text), s.SingleLine(true))
					ui.Text(lang.T("暂不可用")).Style(s.FontSize(10), s.TextColor(t.TextMuted), s.SingleLine(true))
				case market.IsListed(a.symbol) || market.IsPerp(a.symbol) || !series.planReady:
					ui.Text(lang.T("暂不可用")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				default:
					ui.Text(lang.T("近期无突破")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.SingleLine(true))
				}
			})
		})
	})
}

func (a *application) watchChanBiasCard(t *ui.Theme, k palette, bias chanBias) {
	chanCard(k, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(lang.T("多空结构倾向")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
			ui.Box().Style(s.Grow(1))
			ui.Text(lang.T("结构倾向 · 非胜率")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted), s.SingleLine(true))
		})
		if bias.Samples < 35 {
			ui.Text(lang.T("样本不足")).Style(s.FontSize(11.5), s.TextColor(t.TextMuted))
			return
		}
		shortPct := 100 - bias.Long
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(lang.F("多方 %d%%", bias.Long)).Style(s.FontSize(15), s.FontWeight(700), s.FontFeatures("tnum"), s.TextColor(k.upInk), s.SingleLine(true))
			ui.Box().Style(s.Grow(1))
			ui.Text(lang.F("空方 %d%%", shortPct)).Style(s.FontSize(15), s.FontWeight(700), s.FontFeatures("tnum"), s.TextColor(k.downInk), s.SingleLine(true))
		})
		ui.Row().Style(s.Width(s.Fill), s.Height(7), s.Radius(3.5), s.Overflow(s.Clip), s.Gap(2)).Children(func() {
			if bias.Long > 0 {
				ui.Box().Style(s.Grow(float32(bias.Long)), s.Basis(0), s.Height(s.Fill), s.Background(k.up))
			}
			if shortPct > 0 {
				ui.Box().Style(s.Grow(float32(shortPct)), s.Basis(0), s.Height(s.Fill), s.Background(k.down))
			}
		})
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.GapY(6), s.Width(s.Fill)).Children(func() {
			for j, name := range []string{"中枢位置", "线段方向", "最近笔", "MACD动量"} {
				score := bias.Factors[j]
				col := t.TextMuted
				if score > 0 {
					col = k.upInk
				} else if score < 0 {
					col = k.downInk
				}
				ui.Row().Style(s.MinWidth(0), s.Padding(6, 8), s.Radius(6), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line), s.Align(s.Center)).Children(func() {
					ui.Text(lang.T(name)).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.SingleLine(true))
					ui.Box().Style(s.Grow(1))
					ui.Textf("%+d", score).Style(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(col), s.SingleLine(true))
				})
			}
		})
	})
}

func (a *application) watchChanCenterCard(t *ui.Theme, k palette, chart chanChart) {
	chanCard(k, func() {
		ui.Text(lang.T("最近线段中枢")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
		ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(6), s.Width(s.Fill)).Children(func() {
			for _, item := range []struct {
				label string
				count int
			}{
				{lang.T("有效笔"), len(chart.Pens)},
				{lang.T("线段"), len(chart.Segments)},
				{lang.T("中枢"), len(chart.SegmentZones)},
			} {
				chanMetricTile(t, k, item.label, strconv.Itoa(item.count), k.text, k.line)
			}
		})
		if len(chart.SegmentZones) > 0 {
			zone := chart.SegmentZones[len(chart.SegmentZones)-1]
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(8), s.Width(s.Fill)).Children(func() {
				chanMetricTile(t, k, lang.T("上沿 ZG"), a.priceText(a.symbol, zone.High), k.amber, k.amber.Alpha(0.32))
				chanMetricTile(t, k, lang.T("下沿 ZD"), a.priceText(a.symbol, zone.Low), k.amber, k.amber.Alpha(0.32))
			})
		}
	})
}

func (a *application) watchChanCalibrationCard(t *ui.Theme, k palette, samples chanCalibration) {
	chanCard(k, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(lang.T("相似样本结果")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(k.text))
			ui.Box().Style(s.Grow(1))
			chanBadge(fmt.Sprintf("n = %d", samples.Samples), t.TextMuted, k.bg)
		})
		if samples.Samples > 0 {
			upPct := 100 * float64(samples.Up) / float64(samples.Samples)
			flatPct := 100 * float64(samples.Flat) / float64(samples.Samples)
			downPct := 100 * float64(samples.Down) / float64(samples.Samples)
			ui.Row().Style(s.Width(s.Fill), s.Height(7), s.Radius(3.5), s.Overflow(s.Clip), s.Gap(2)).Children(func() {
				if samples.Up > 0 {
					ui.Box().Style(s.Grow(float32(samples.Up)), s.Basis(0), s.Height(s.Fill), s.Background(k.up))
				}
				if samples.Flat > 0 {
					ui.Box().Style(s.Grow(float32(samples.Flat)), s.Basis(0), s.Height(s.Fill), s.Background(k.muted.Alpha(0.55)))
				}
				if samples.Down > 0 {
					ui.Box().Style(s.Grow(float32(samples.Down)), s.Basis(0), s.Height(s.Fill), s.Background(k.down))
				}
			})
			ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(6), s.Width(s.Fill)).Children(func() {
				chanMetricTile(t, k, lang.T("上涨"), fmt.Sprintf("%.1f%%", upPct), k.upInk, k.line)
				chanMetricTile(t, k, lang.T("横盘"), fmt.Sprintf("%.1f%%", flatPct), t.TextMuted, k.line)
				chanMetricTile(t, k, lang.T("下跌"), fmt.Sprintf("%.1f%%", downPct), k.downInk, k.line)
			})
		}
		if samples.Samples > 0 {
			lo, hi := chanlun.Wilson95(samples.Up, samples.Samples)
			ui.Textf("%s %.1f%% – %.1f%%", lang.T("上涨频率95% Wilson区间"), 100*lo, 100*hi).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
			ui.Text(lang.T("历史频率区间，不代表未来概率。")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
		}
		if samples.Samples < 20 {
			ui.Column().Style(s.Width(s.Fill), s.Padding(5, 8), s.Radius(6), s.Background(k.amber.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(k.amber.Alpha(0.3))).Children(func() {
				ui.Text(lang.T("样本不足20，仅供观察")).Style(s.FontSize(11), s.TextColor(k.amber))
			})
		}
	})
}

// Tracking page reuses the original immutable forecast history.
func (a *application) watchChanForecastHistory(t *ui.Theme, k palette, series *series, onPress func(bool)) {
	if len(series.forecastHistory) > 0 {
		ui.Button(lang.F("方案历史（%d）", len(series.forecastHistory))).Key("chan-forecast-history").OnPress(onPress).OnClick(func() {
			series.forecastHistoryOpen = !series.forecastHistoryOpen
			a.refreshAnalysisUI()
		})
		if series.forecastHistoryOpen {
			for i := len(series.forecastHistory) - 1; i >= 0; i-- {
				record := series.forecastHistory[i]
				side := record.selectedSide()
				created := time.UnixMilli(record.Created).In(a.set.Chart.loc()).Format("01-02 15:04")
				ui.Text(lang.F("生成 %s · %s · %s", created, lang.T(chanForecastSnapshotStatus(record.Status)), lang.T(chanForecastSnapshotReason(record.Reason)))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
				ui.Text(lang.F("入场 %s–%s · 止损 %s · 止盈 %s / %s", a.priceText(a.symbol, side.ZoneLow), a.priceText(a.symbol, side.ZoneHigh), a.priceText(a.symbol, side.InvalidationPrice), a.priceText(a.symbol, side.Targets[0].Price), a.priceText(a.symbol, side.Targets[1].Price))).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
			}
		}
	}

}
