package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/wave"
)

func waveDegreeDisplayName(d wave.Degree) string {
	if lang.Traditional() {
		return lang.T(d.NameCN())
	}
	if !lang.Chinese() {
		return string(d)
	}
	return d.NameCN()
}

func waveStatusLabel(status string, skipped bool) string {
	if skipped {
		return lang.T("样本不足")
	}
	switch status {
	case "active":
		return lang.T("进行中")
	case "provisional":
		return lang.T("待确认")
	case "complete":
		return lang.T("已走完")
	case "invalidated":
		return lang.T("已失效")
	case "conflict":
		return lang.T("待重数")
	case "blocked":
		return lang.T("等待父级")
	default:
		return lang.T("数据不足")
	}
}

func waveHeadingText(row *wave.LevelResult) string {
	name := waveDegreeDisplayName(row.Level)
	if row.Skipped {
		return fmt.Sprintf("%s · %s", name, lang.T("样本不足，暂不参考"))
	}
	if row.Active == nil {
		return fmt.Sprintf("%s · %s", name, waveStatusLabel(row.Status, false))
	}
	dirWord := lang.T("上涨")
	if row.Active.Direction <= 0 {
		dirWord = lang.T("下跌")
	}
	broken := ""
	switch row.Status {
	case "invalidated":
		broken = lang.T("已失效")
	case "conflict":
		broken = lang.T("结构冲突")
	}
	if !lang.Chinese() {
		stage := "Wave " + row.Active.Label
		if broken != "" {
			return fmt.Sprintf("%s · %s · %s", name, stage, broken)
		}
		if row.Status == "provisional" {
			return fmt.Sprintf("%s · %s %s (Provisional)", name, stage, dirWord)
		}
		return fmt.Sprintf("%s · %s %s", name, stage, dirWord)
	}
	wText := row.Active.Label + " 浪"
	if len(row.Active.Label) == 1 && row.Active.Label[0] >= '1' && row.Active.Label[0] <= '5' {
		wText = "第 " + row.Active.Label + " 浪"
	}
	if broken != "" {
		return fmt.Sprintf("%s · %s · %s", name, wText, broken)
	}
	if row.Status == "provisional" {
		return fmt.Sprintf("%s · 疑似 %s%s（待确认）", name, wText, dirWord)
	}
	return fmt.Sprintf("%s · %s%s中", name, wText, dirWord)
}

func waveFibSummaryTexts(a *application, r *wave.FibRuler) (anchorText, posText string) {
	if r == nil {
		return "", ""
	}
	if lang.Chinese() && !lang.Traditional() {
		note := ""
		if !r.Confirmed {
			if r.Direction > 0 {
				note = "（高点暂定）"
			} else {
				note = "（低点暂定）"
			}
		}
		return r.AnchorDesc + note, r.PositionDesc
	}
	note := " (Confirmed)"
	if !r.Confirmed {
		if r.Direction > 0 {
			note = " (Provisional high)"
		} else {
			note = " (Provisional low)"
		}
	}
	anchorText = fmt.Sprintf("Anchor: %s %s -> %s %s%s",
		r.Start.Time, a.priceText(a.symbol, r.Start.Price),
		r.End.Time, a.priceText(a.symbol, r.End.Price), note)

	switch r.Position.State {
	case "at":
		if r.Position.Lower != nil {
			posText = fmt.Sprintf("Price %s is near Fib %.3f (%s)", a.priceText(a.symbol, r.CurrentPrice), r.Position.Lower.Ratio, a.priceText(a.symbol, r.Position.Lower.Price))
		}
	case "between":
		if r.Position.Lower != nil && r.Position.Upper != nil {
			posText = fmt.Sprintf("Price %s between Fib %.3f (%s) and %.3f (%s)",
				a.priceText(a.symbol, r.CurrentPrice),
				r.Position.Lower.Ratio, a.priceText(a.symbol, r.Position.Lower.Price),
				r.Position.Upper.Ratio, a.priceText(a.symbol, r.Position.Upper.Price))
		}
	case "above":
		if r.Position.Lower != nil {
			posText = fmt.Sprintf("Price %s above Fib %.3f (%s)", a.priceText(a.symbol, r.CurrentPrice), r.Position.Lower.Ratio, a.priceText(a.symbol, r.Position.Lower.Price))
		}
	case "below":
		if r.Position.Upper != nil {
			posText = fmt.Sprintf("Price %s below Fib %.3f (%s)", a.priceText(a.symbol, r.CurrentPrice), r.Position.Upper.Ratio, a.priceText(a.symbol, r.Position.Upper.Price))
		}
	}
	return anchorText, posText
}

func waveScenarioTexts(a *application, sc wave.Scenario) (title, trigger, impact string) {
	if lang.Chinese() && !lang.Traditional() {
		return fmt.Sprintf("方案 %d · %s", sc.ID, sc.Name), sc.Trigger, sc.ParentImpact
	}
	switch sc.Code {
	case "normal":
		title = fmt.Sprintf("Scenario %d · Trend Continuation", sc.ID)
	case "alternate":
		title = fmt.Sprintf("Scenario %d · Extension / Consolidation", sc.ID)
	default:
		title = fmt.Sprintf("Scenario %d · Invalidation Breakdown", sc.ID)
	}
	if !sc.Visible {
		return title, "Waiting for confirmed reversal or cleaner structural room.", "Wait for parent degree clarity."
	}
	if sc.Invalidation != nil && sc.Targets != nil {
		verb := "Hold above"
		if sc.Invalidation.Breach == "above" {
			verb = "Stay below"
		}
		if sc.Code == "invalidation" {
			verb = "If breached"
		}
		trigger = fmt.Sprintf("%s %s (%s); targets %s–%s.",
			verb, a.priceText(a.symbol, sc.Invalidation.Price), sc.Route,
			a.priceText(a.symbol, sc.Targets[0]), a.priceText(a.symbol, sc.Targets[1]))
	} else {
		trigger = "Monitoring active structure."
	}
	impact = "Higher degree structure remains intact while parent boundary holds."
	if sc.Code == "invalidation" {
		impact = "Recount current degree; check whether parent defense is also breached."
	}
	return title, trigger, impact
}

func waveRowDiagnosticText(row *wave.LevelResult) string {
	if row == nil || row.Message == "" {
		return ""
	}
	if lang.Chinese() && !lang.Traditional() {
		return row.Message
	}
	switch row.Status {
	case "insufficient":
		return fmt.Sprintf("%s: insufficient closed bars (%d bars, %d pivots).", row.Level, row.ClosedBars, row.PivotCount)
	case "blocked":
		return fmt.Sprintf("%s: waiting for parent wave anchor.", row.Level)
	case "invalidated":
		if row.Breach != nil {
			return fmt.Sprintf("%s defense breached at %.2f on %s.", row.Breach.Level, row.Breach.Price, row.Breach.Date)
		}
		return "Structural defense breached; recount required."
	case "conflict":
		return "Rule conflict detected; awaiting fresh pivot sequence."
	case "provisional":
		return "Provisional leg started; awaiting next close confirmation."
	case "complete":
		return "Subdivision complete; watching for next directional leg."
	default:
		return "Active leg in progress; watching bar close for next pivot."
	}
}

func (a *application) activeWaveIndicator() *indicator {
	// Prefer an active visible "wave" indicator deterministically over "autofib".
	for i := range a.indicators {
		ind := &a.indicators[i]
		if !ind.Hidden && ind.Kind == "wave" {
			return ind
		}
	}
	for i := range a.indicators {
		ind := &a.indicators[i]
		if !ind.Hidden && ind.Kind == "autofib" {
			return ind
		}
	}
	return nil
}

func (a *application) watchWaveDetail(t *ui.Theme, k palette, hasAbove bool, onPress func(bool)) bool {
	ind := a.activeWaveIndicator()
	if ind == nil {
		return false
	}
	s := a.seriesFor(ind)
	res, ok := a.displayWaveResult(s)
	page := a.waveWorkspacePage.normalized()
	cw := a.currentWaveConfluence(s)
	fullCurrent := s.wave != nil && s.wave.hasResult && s.wave.resultRequestID == s.wave.latestRequestID && a.waveResultMatchesContext(s.wave) && !res.HistoryLimited
	refreshing := a.waveResultRefreshing(s.wave)
	referenceOnly := waveReferenceOnly(s, res)

	col := ui.Column().Key("watch-detail-wave").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14, 10, 14), mygostyle.Gap(10))
	if hasAbove {
		col.Style(mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line))
	}
	col.Children(func() {
		scaleIdx := 12
		if ind.Kind == "autofib" {
			scaleIdx = 6
		}
		ui.Button(lang.T("分析设置")).Key("wave-workspace-settings").OnPress(onPress).OnClick(func() {
			a.waveWorkspaceSettingsOpen = !a.waveWorkspaceSettingsOpen
			a.refreshAnalysisUI()
		})
		if a.waveWorkspaceSettingsOpen {
			// Header + Sensitivity Preset Quick Switch.
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				ui.Text(lang.T("艾略特波浪")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
				ui.Box().Style(mygostyle.Grow(1))
				if ind.Kind == "wave" {
					ui.Row().Style(mygostyle.NoShrink(true), mygostyle.Padding(2), mygostyle.Radius(6), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Gap(2)).Children(func() {
						curPreset := 0
						if len(ind.Params) > 0 {
							curPreset = int(ind.Params[0])
						}
						for _, p := range []struct {
							idx   int
							key   string
							label string
						}{
							{1, "wave-preset-fine", "精细"},
							{0, "wave-preset-std", "标准"},
							{2, "wave-preset-macro", "宏观"},
						} {
							selected := curPreset == p.idx
							btn := ui.ButtonBase().Key(p.key).Style(mygostyle.Height(21), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T(p.label))
							fg, w := t.TextMuted, 500
							if selected {
								btn.Style(mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
								fg, w = k.text, 600
							} else {
								btn.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
								btn.Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Color{}))
							}
							btn.Children(func() {
								ui.Text(lang.T(p.label)).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(mygostyle.Weight(w)), mygostyle.TextColor(fg), mygostyle.SingleLine(true))
							}).OnPress(onPress).OnClick(func() {
								switchWaveIndicatorPreset(ind, wavePresetForChoice(p.idx))
								if s.wave != nil {
									s.wave.syncKey = ""
								}
								a.save()
							})
						}
					})
				}
			})

			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				ui.Text(lang.T("价格尺度")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
				ui.Box().Style(mygostyle.Grow(1))
				cur := 0
				if len(ind.Params) > scaleIdx {
					cur = int(ind.Params[scaleIdx])
				}
				ui.Row().Style(mygostyle.NoShrink(true), mygostyle.Padding(2), mygostyle.Radius(6), mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Gap(2)).Children(func() {
					for _, p := range []struct {
						idx   int
						key   string
						label string
					}{{0, "wave-scale-auto", "自动"}, {1, "wave-scale-linear", "线性"}, {2, "wave-scale-log", "对数"}} {
						btn := ui.ButtonBase().Key(p.key).Style(mygostyle.Height(21), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T(p.label))
						fg, w := t.TextMuted, 500
						if cur == p.idx {
							btn.Style(mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
							fg, w = k.text, 600
						} else {
							btn.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
							btn.Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Color{}))
						}
						btn.Children(func() {
							ui.Text(lang.T(p.label)).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(mygostyle.Weight(w)), mygostyle.TextColor(fg), mygostyle.SingleLine(true))
						}).OnPress(onPress).OnClick(func() {
							applyWaveIndicatorParamChange(ind, scaleIdx, float64(p.idx))
							if s.wave != nil {
								s.wave.syncKey = ""
							}
							a.save()
						})
					}
				})
			})
		}
		if page == waveWorkspaceOverview || page == waveWorkspaceTracking {
			if ok && res.ScaleUsed == wave.ScaleLog {
				label := lang.T("对数")
				if cur := scaleChoiceOf(ind, scaleIdx); cur == 0 {
					label = lang.T("对数(自动)")
				}
				ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
					analysisBadge(label, k.accent, k.accent.Alpha(0.14))
					ui.Text(lang.T("自动：价格跨度达 10 倍以上（如合股/杠杆 ETF）时自动切换对数百分比波浪计算")).Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted))
				})
			} else if ok && res.ScaleUsed != wave.ScaleLog && res.PriceSpanRatio >= wave.AutoLogPriceRatio {
				ui.Textf(lang.T("历史价格跨度达 %.0f 倍，线性尺度易失真，建议切至对数尺度"), res.PriceSpanRatio).Style(mygostyle.FontSize(10), mygostyle.TextColor(k.down))
				if res.PriceSpanRatio >= 1000 {
					ui.Text(lang.F("历史价格跨度异常大，请核对复权口径（%s）；对数尺度不能修复数据问题。", waveAdjustmentTag(a, a.symbol))).Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted))
				}
			}

		}
		if !ok {
			a.watchWaveWorkspaceDegrees(t, k, res)
			analysisCard(k, func() { a.watchWaveAvailability(t, k, s.wave, onPress) })
			if page == waveWorkspaceTracking {
				a.watchWaveSnapshotCard(t, k, s)
			}
			return
		}

		if res.HistoryLimited {
			analysisCard(k, func() {
				ui.Text(lang.T("波浪历史受限 · 仅供参考")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.amber))
				ui.Text(lang.F("日线覆盖：%s 至 %s · %d 根", res.HistoryLimitedStart, res.HistoryLimitedEnd, res.HistoryLimitedBars)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
				if res.HistoryLimitedGap != "" {
					ui.Text(lang.F("最后缺口：%s；仅使用缺口后的连续历史", res.HistoryLimitedGap)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.amber))
				}
				ui.Text(lang.T("历史起始周、月、季可能不完整；仅作结构参考。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
				ui.Text(lang.T("供应商历史校验失败，仅使用近期连续日线；完整推演、快照及共振暂停。")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
				a.waveRetryButton(t, k, s.wave, onPress)
			})
		}
		if referenceOnly && !res.HistoryLimited {
			analysisCard(k, func() {
				ui.Text(lang.T("历史校验失败，本地结构仅供参考")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.amber))
				ui.Text(lang.T("历史受限，暂停推演、快照及共振")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
			})
		}
		if page != waveWorkspaceStructure {
			a.watchWaveWorkspaceDegrees(t, k, res)
		}
		deg := a.selectedWaveDegree(res)
		row := res.Levels[deg]

		if page == waveWorkspaceStructure {
			// Card 1: Multi-Degree Cascade Hierarchy (3M -> 1M -> 1W -> 1D -> 4H -> 1H).
			analysisCard(k, func() {
				ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
					ui.Text(lang.T("多周期串联")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
					ui.Box().Style(mygostyle.Grow(1))
					topLabel := lang.T("可用最高级")
					if fullCurrent {
						topLabel = lang.T("最高级")
					}
					analysisBadge(fmt.Sprintf("%s %s", topLabel, waveDegreeDisplayName(res.HighestLevel)), k.accent, k.accent.Alpha(0.14))
				})
				if res.Chain != "" {
					chainDisplay := res.Chain
					if !lang.Chinese() {
						chainDisplay = strings.NewReplacer(
							"4 小时", "4H ", "1 小时", "1H ",
							"季", "3M ", "月", "1M ", "周", "1W ", "日", "1D ", "4时", "4H ", "1时", "1H ",
						).Replace(res.Chain)
					}
					ui.Text(chainDisplay).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
				}
				for _, d := range waveWorkspaceDegrees(res) {
					lvl := res.Levels[d]
					if lvl == nil {
						ui.Row().Key("wave-degree-missing-"+string(d)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6, 8), mygostyle.Gap(6)).Children(func() {
							ui.Text(string(d)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(700), mygostyle.TextColor(t.TextMuted))
							ui.Text(lang.T("该级别数据暂不可用")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
						})
						continue
					}
					selected := d == deg
					btn := ui.ButtonBase().Key("wave-deg-"+string(d)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6, 8), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer))
					if selected {
						btn.Style(mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.accent.Alpha(0.65)))
					} else {
						btn.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
						btn.Style(mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
					}
					btn.Children(func() {
						ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
							ui.Text(string(d)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(700), mygostyle.TextColor(k.accent), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
							ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(1)).Children(func() {
								ui.Text(waveHeadingText(lvl)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
								if lvl.Active != nil {
									ui.Textf("%s · %s", lvl.Active.AnchorStartTime, a.priceText(a.symbol, lvl.Active.AnchorStartPrice)).
										Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
								} else if lvl.Parent != nil {
									ui.Textf("%s %s", lang.T("父级起点"), lvl.Parent.AnchorStartTime).
										Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
								}
							})
							if lvl.Active != nil {
								col := k.up
								if lvl.Active.Invalidation.Breach == "above" {
									col = k.down
								}
								if lvl.Status == "invalidated" || lvl.Status == "conflict" {
									col = t.TextMuted
									ui.Text(a.priceText(a.symbol, lvl.Active.Invalidation.Price)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
									analysisBadge(waveStatusLabel(lvl.Status, false), k.down, k.down.Alpha(0.14))
								} else {
									ui.Text(a.priceText(a.symbol, lvl.Active.Invalidation.Price)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
								}
							} else {
								analysisBadge(waveStatusLabel(lvl.Status, lvl.Skipped), t.TextMuted, k.field)
							}
						})
					}).Disabled(!waveWorkspaceDegreeAvailable(res, d)).OnPress(onPress).OnClick(func() {
						a.waveDegree = d
						a.refreshAnalysisUI()
					})
				}
			})

		}
		if row != nil {
			if page == waveWorkspaceOverview || page == waveWorkspaceTracking {
				// Card 2: Active Wave Stage, Parent Context, Confirmed vs Pending & Diagnostics.
				analysisCard(k, func() {
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
						ui.Textf("%s · %s", waveDegreeDisplayName(row.Level), lang.T("波浪状态")).
							Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
						ui.Box().Style(mygostyle.Grow(1))
						sFG, sBG := t.TextMuted, k.bg
						switch row.Status {
						case "active":
							sFG, sBG = k.up, k.up.Alpha(0.14)
						case "provisional":
							sFG, sBG = k.amber, k.amber.Alpha(0.16)
						case "invalidated", "conflict":
							sFG, sBG = k.down, k.down.Alpha(0.14)
						}
						analysisBadge(waveStatusLabel(row.Status, row.Skipped), sFG, sBG)
					})

					ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(8), mygostyle.GapY(6), mygostyle.Width(mygostyle.Fill)).Children(func() {
						stageVal := "—"
						dirVal := "—"
						defVal := "—"
						if row.Active != nil {
							stageVal = row.Active.Label
							if row.Active.Direction > 0 {
								dirVal = lang.T("多头上升")
							} else {
								dirVal = lang.T("空头下行")
							}
							defVal = a.priceText(a.symbol, row.Active.Invalidation.Price)
						}
						parentVal := waveParentMissingLabel(row.Level, (fullCurrent || refreshing) && !res.HistoryLimited)
						if row.Parent != nil {
							pDir := lang.T("多")
							if row.Parent.Direction <= 0 {
								pDir = lang.T("空")
							}
							parentVal = fmt.Sprintf("%s %s", waveDegreeDisplayName(row.Parent.Level), pDir)
						}
						chanMetricTile(t, k, lang.T("当前波段"), stageVal, k.text, k.line)
						chanMetricTile(t, k, lang.T("趋势方向"), dirVal, k.text, k.line)
						chanMetricTile(t, k, lang.T("父级波浪"), parentVal, k.text, k.line)
						chanMetricTile(t, k, lang.T("结构失效位"), defVal, k.amber, k.amber.Alpha(0.32))
					})

					pendingTxt := lang.T("无待确认摆动")
					if row.Pending != nil {
						pendingTxt = fmt.Sprintf("%s · %s", row.Pending.Time, a.priceText(a.symbol, row.Pending.Price))
					}
					ui.Text(lang.F("已确认拐点 %d 个 · 未确认：%s", row.PivotCount, pendingTxt)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))

					if diag := waveRowDiagnosticText(row); diag != "" {
						ui.Text(diag).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
					}
					if res.Quality.OmittedDaily > 0 || res.Quality.Omitted4H > 0 {
						ui.Text(lang.F("数据缺口：已跳过 %d 个日以上周期、%d 根 4H 柱", res.Quality.OmittedDaily, res.Quality.Omitted4H)).
							Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.amber))
					}
					srcTag := lang.T("本地分析 · 多周期未同步")
					if res.HistoryLimited {
						srcTag = lang.T("波浪历史受限 · 仅供参考")
					} else if fullCurrent {
						srcTag = lang.T("多周期串联已同步")
					} else if refreshing {
						srcTag = lang.T("上次多周期结果 · 更新中")
					}
					stamp := res.AsOf
					if res.AsOfMs > 0 {
						stamp = time.UnixMilli(res.AsOfMs).In(a.set.Chart.loc()).Format("01-02 15:04:05")
					}
					ui.Textf("%s · %s", srcTag, stamp).Style(mygostyle.FontSize(10), mygostyle.TextColor(t.TextMuted))
					a.watchWaveAvailability(t, k, s.wave, onPress)
				})

			}
			// Card 3: Auto Fibonacci Summary.
			if !referenceOnly && (page == waveWorkspaceOverview || page == waveWorkspaceStructure) && row.Fibonacci != nil {
				analysisCard(k, func() {
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
						ui.Text(lang.T("自动斐波那契")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
						ui.Box().Style(mygostyle.Grow(1))
						confLbl := lang.T("已确认")
						if !row.Fibonacci.Confirmed {
							confLbl = lang.T("暂定")
						}
						analysisBadge(confLbl, k.amber, k.amber.Alpha(0.14))
					})
					anchorTxt, posTxt := waveFibSummaryTexts(a, row.Fibonacci)
					ui.Text(anchorTxt).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
					if row.Fibonacci.HasGoldenZone {
						ui.Textf("%s: %s – %s", lang.T("黄金分割区"),
							a.priceText(a.symbol, row.Fibonacci.GoldenZone[0]),
							a.priceText(a.symbol, row.Fibonacci.GoldenZone[1])).
							Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.amber))
					}
					if posTxt != "" {
						ui.Text(posTxt).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.text))
					}
				})
			}

			if page == waveWorkspaceOverview && !referenceOnly {
				// Existing scenario targets only; retain conditions on the scenario page.
				for _, sc := range row.Scenarios {
					if sc.Visible && sc.Targets != nil {
						analysisCard(k, func() {
							title, trigger, _ := waveScenarioTexts(a, sc)
							ui.Text(title).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
							ui.Textf("%s: %s – %s", lang.T("目标区间"), a.priceText(a.symbol, sc.Targets[0]), a.priceText(a.symbol, sc.Targets[1])).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.accent))
							ui.Text(trigger).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
						})
						break
					}
				}
			}
			if page == waveWorkspaceScenario && !referenceOnly {
				// Card 4: Three Conditional Scenarios with Visibility Toggles.
				analysisCard(k, func() {
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
						ui.Text(lang.T("条件走势方案")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
						ui.Box().Style(mygostyle.Grow(1))
						ui.Text(lang.T("条件推演 · 非胜率")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
					})
					for i, sc := range row.Scenarios {
						if i >= 3 {
							break
						}
						title, trigger, impact := waveScenarioTexts(a, sc)
						ui.Column().Key("wave-scen-"+strconv.Itoa(i)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(7, 8), mygostyle.Gap(4), mygostyle.Radius(6), mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
							ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
								shown := !a.waveScenarioHidden[i] && sc.Visible
								chk := ui.ButtonBase().Key("wave-scen-vis-"+strconv.Itoa(i)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.Radius(3), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).
									Label(title)
								if shown {
									chk.Style(mygostyle.Background(k.accent))
								} else {
									chk.Style(mygostyle.Background(k.field), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line))
								}
								chk.Children(func() {
									if shown {
										ui.Text("✓").Style(mygostyle.FontSize(10), mygostyle.FontWeight(700), mygostyle.TextColor(mygostyle.Hex("#ffffff")))
									}
								}).Disabled(!sc.Visible).OnPress(onPress).OnClick(func() {
									a.waveScenarioHidden[i] = !a.waveScenarioHidden[i]
									a.refreshAnalysisUI()
								})
								ui.Text(title).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
							})
							if sc.Targets != nil {
								ui.Textf("%s: %s – %s", lang.T("目标区间"),
									a.priceText(a.symbol, sc.Targets[0]), a.priceText(a.symbol, sc.Targets[1])).
									Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.accent))
							}
							ui.Text(trigger).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
							if i == 2 && sc.Visible && impact != "" {
								ui.Text(impact).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.down))
							}
						})
					}
				})
			}
		}

		if page == waveWorkspaceStructure || page == waveWorkspaceScenario || row == nil {
			analysisCard(k, func() { a.watchWaveAvailability(t, k, s.wave, onPress) })
		}
		if page == waveWorkspaceTracking {
			a.watchWaveSnapshotCard(t, k, s)
		}
		if page == waveWorkspaceOverview {
			a.watchWaveConfluenceResult(t, k, cw)
		}
	})
	return true
}

// Accept only sanitized HTTP codes and numeric page metadata.
var waveHTTPDiagnosticPattern = regexp.MustCompile(`^(HTTP [1-5][0-9]{2}(?: [A-Z0-9_]{1,64})?(?: \(-?[0-9]{1,10}\))?)$`)
var wavePageDiagnosticPattern = regexp.MustCompile(`^(.*?) \| (seed|history) count=([0-9]{1,4}) cursor=([0-9]{1,19}) retry=([01])$`)

func wavePageDetail(parts []string) string {
	if parts == nil {
		return ""
	}
	stage := lang.T("首批日线")
	if parts[2] == "history" {
		stage = lang.T("历史分页")
	}
	msg := "\n" + lang.F("%s · 请求 %s 根 · 重试 %s 次", stage, parts[3], parts[5])
	if parts[2] == "history" {
		msg += "\n" + lang.F("历史游标(ms)：%s", parts[4])
	}
	return msg
}

// Display only known diagnostic codes, never a raw transport/server error.
var waveRecentDiagnosticPattern = regexp.MustCompile(`^wave recent daily (500|200): (.*)$`)
var waveRecentDatePattern = regexp.MustCompile(`^(RECENT_GAP|RECENT_STALE|RECENT_SUFFIX_TOO_SHORT) ([0-9]{4}-[0-9]{2}-[0-9]{2})$`)

func waveDiagnosticDetail(raw string) string {
	first, rest, hasMore := strings.Cut(raw, "\n")
	if hasMore {
		msg := waveDiagnosticDetail(first)
		for _, line := range strings.Split(rest, "\n") {
			parts := waveRecentDiagnosticPattern.FindStringSubmatch(line)
			if parts == nil {
				continue
			}
			reason := parts[2]
			label := ""
			switch reason {
			case "RECENT_CALENDAR_UNVERIFIED", "RECENT_EMPTY", "RECENT_BAR_CLOSE_UNVERIFIED", "RECENT_INVALID_OHLCV", "RECENT_TOO_SHORT", "RECENT_INVALID_ROWS":
				label = reason
			default:
				if waveRecentDatePattern.MatchString(reason) {
					label = reason
				} else {
					label = waveDiagnosticDetail("wave daily history: " + reason)
				}
			}
			msg += "\n" + lang.F("近期日线 %s 根：%s", parts[1], label)
		}
		return msg
	}
	prefix := "wave daily history: "
	if strings.HasPrefix(raw, prefix) {
		code := strings.TrimPrefix(raw, prefix)
		page := wavePageDiagnosticPattern.FindStringSubmatch(code)
		if page != nil {
			code = page[1]
		}
		switch code {
		case "AMBIGUOUS_HISTORY", "CONFLICTING_CANDLES", "INVALID_SESSION", "INVALID_OHLCV", "UNVERIFIED_CANDLES", "ENDPOINT_RESYNC", "EMPTY_CANDLES", "HUB_REQUEST_FAILED", "TIMEOUT", "CANCELLED":
			label := map[string]string{"AMBIGUOUS_HISTORY": "历史数据口径不明确", "CONFLICTING_CANDLES": "历史K线相互冲突", "INVALID_SESSION": "交易时段不匹配", "INVALID_OHLCV": "K线 OHLCV 或时间戳无效", "UNVERIFIED_CANDLES": "历史K线未经核验", "ENDPOINT_RESYNC": "行情连接正在重新同步", "EMPTY_CANDLES": "历史K线为空", "HUB_REQUEST_FAILED": "Hub 请求失败", "TIMEOUT": "请求超时", "CANCELLED": "请求已取消"}[code]
			return lang.F("日线历史数据失败：%s", lang.T(label)) + wavePageDetail(page)
		}
		if parts := waveHTTPDiagnosticPattern.FindStringSubmatch(code); parts != nil {
			return lang.F("日线历史数据失败：%s", parts[1]) + wavePageDetail(page)
		}
		return lang.T("日线历史数据请求失败")
	}
	if raw == "wave analysis has no daily bars" {
		return lang.T("缺少有效日线历史数据")
	}
	return ""
}

// Retry through the existing data manager; its shared upstream backoff
// still applies. Never bypass source or closed-bar validation.
func (a *application) waveRetryButton(t *ui.Theme, k palette, s *waveSeriesState, onPress func(bool)) {
	ui.ButtonBase().Key("wave-retry").Style(mygostyle.Height(24), mygostyle.Padding(0, 10), mygostyle.Radius(4), mygostyle.Background(k.field), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("重试")).Children(func() {
		ui.Text(lang.T("重试")).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted))
	}).OnPress(onPress).OnClick(func() {
		if s == nil || s.busy {
			return
		}
		if !a.replay.active && (waveVendorHistoryFailed(s) || (s.hasResult && s.result.HistoryLimited)) {
			key := wavePanelFailureKey(a.symbol, analysisSessionTag(a, a.symbol), waveAdjustmentTag(a, a.symbol), waveSourceTag(a, a.symbol))
			if !a.waveData.retryPanelDaily(key, time.Now().Add(time.Duration(a.clock)*time.Millisecond)) {
				return
			}
		}
		s.retryKey = ""
		s.syncKey = ""
		a.refreshAnalysisUI()
	})
}

func waveParentMissingLabel(d wave.Degree, full bool) string {
	if d == wave.Degree3M {
		return lang.T("无（最高级）")
	}
	if !full {
		return lang.T("父级未获取")
	}
	return lang.T("父级尚未形成")
}
func (a *application) watchWaveAvailability(t *ui.Theme, k palette, s *waveSeriesState, onPress func(bool)) {
	ui.Text(lang.T(waveAnalysisStatus(s))).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
	if reason := a.waveHubSourceBlockReason(a.symbol); reason != "" {
		ui.Text(lang.T(reason)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.amber))
	}
	if s != nil && !s.busy && s.err != "" {
		if detail := waveDiagnosticDetail(s.err); detail != "" {
			ui.Text(detail).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		a.waveRetryButton(t, k, s, onPress)
	}
}
