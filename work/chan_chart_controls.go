package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func (a *application) chanChartControls(k palette) {
	// Keep the Chan buttons above chart legend input targets in a narrow plot.
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != forkChanKind || ind.Hidden {
			continue
		}
		series := a.seriesFor(ind)
		fresh := a.chanDataFresh()
		activeSide, hasForecastSide := a.activeChanForecastSide(series.forecast)
		showCallouts := chanShowCallouts(ind.Params)
		showSides := showCallouts && (a.chanShowPlan || (fresh && hasForecastSide))
		at := a.chanChartControlRect(showCallouts, showSides)
		top := at.Y - a.bounds.Y
		right := a.bounds.X + a.bounds.W - at.X - at.W
		ui.Row().Key("chan-plan-toggle").Style(s.Position(s.Absolute), s.Top(top), s.Right(right), s.Gap(3)).Children(func() {
			calloutsBtn := ui.ButtonBase().Key("chan-callouts-toggle").Style(s.Padding(5, 10), s.Radius(4), s.Cursor(s.CursorPointer)).
				Label(lang.T("价位")).Tooltip(lang.T("显示或隐藏图表价位标注及缠论价位面板"))
			calloutsColor := k.text
			if showCallouts {
				calloutsBtn.Style(s.Background(k.accent))
				calloutsColor = s.Hex("#ffffff")
			} else {
				calloutsBtn.Style(s.Background(k.field))
			}
			calloutsBtn.Children(func() {
				ui.Text(lang.T("价位")).Style(s.FontSize(12), s.TextColor(calloutsColor))
			}).OnClick(func() {
				// Preserve the original callout toggle, including its
				// persisted indicator parameter. The dock follows the
				// new visibility on this explicit chart-button action.
				ind.fix()
				if showCallouts {
					ind.Params[7] = 0
				} else {
					ind.Params[7] = 1
				}
				a.set.ChanPricePane = !showCallouts
				a.save()
				a.refreshAnalysisUI()
			})
			if !showCallouts {
				return
			}
			for _, mode := range []struct {
				plan  bool
				label string
			}{{false, "预判"}, {true, "计划"}} {
				selected := a.chanShowPlan == mode.plan
				button := ui.ButtonBase().Key("chan-mode-"+mode.label).Style(s.Padding(5, 10), s.Radius(4), s.Cursor(s.CursorPointer)).Label(lang.T(mode.label))
				if selected {
					button.Style(s.Background(k.accent))
				} else {
					button.Style(s.Background(k.field))
				}
				color := k.text
				if selected {
					color = s.Hex("#ffffff")
				}
				button.Children(func() {
					ui.Text(lang.T(mode.label)).Style(s.FontSize(12), s.TextColor(color))
				}).OnClick(func() {
					a.chanShowPlan = mode.plan
					a.refreshAnalysisUI()
					a.cell.repaintData()
				})
			}
			if showSides {
				isShort := a.chanShort
				if !a.chanShowPlan {
					isShort = activeSide.Side == "short"
				}
				for _, choice := range []struct {
					short bool
					label string
				}{{false, "做多"}, {true, "做空"}} {
					selected := isShort == choice.short
					button := ui.ButtonBase().Key("chan-chart-"+choice.label).Style(s.Padding(5, 10), s.Radius(4), s.Cursor(s.CursorPointer)).Label(lang.T(choice.label))
					if selected {
						if choice.short {
							button.Style(s.Background(s.Hex("#c33549")))
						} else {
							button.Style(s.Background(s.Hex("#087c67")))
						}
					} else {
						button.Style(s.Background(k.field))
					}
					color := k.text
					if selected {
						color = s.Hex("#ffffff")
					}
					button.Children(func() {
						ui.Text(lang.T(choice.label)).Style(s.FontSize(12), s.TextColor(color))
					}).OnClick(func() {
						a.chanShort = choice.short
						if !a.chanShowPlan {
							if choice.short {
								a.chanForecastPick = -1
							} else {
								a.chanForecastPick = 1
							}
							a.chanForecastGen = a.gen
						}
						a.refreshAnalysisUI()
						a.cell.repaintData()
					})
				}
			}
		})
		break
	}
}

// chanChartControlRect matches the chart control row's occupied bounds.
func (a *application) chanChartControlRect(showCallouts, showSides bool) ui.Rect {
	width := float32(60)
	if showCallouts {
		width = 165
		if showSides {
			width = 275
		}
	}
	right := float32(axisW + 12)
	if a.shownCells() > 1 {
		right += cellFrameButtonSize
	}
	at := ui.Rect{X: a.bounds.X + a.bounds.W - right - width, Y: a.bounds.Y + 8, W: width, H: 28}
	if f := a.favRect(); meets(at, f) {
		at.Y = f.Y + f.H + 6
	}
	return at
}

func (a *application) chanHeaderObstacles() []ui.Rect {
	var out []ui.Rect
	if bar := a.favRect(); bar.W > 0 && bar.H > 0 {
		out = append(out, bar)
	}
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != forkChanKind || ind.Hidden || !chanShowCallouts(ind.Params) {
			continue
		}
		_, hasSide := a.activeChanForecastSide(a.seriesFor(ind).forecast)
		showSides := a.chanShowPlan || (a.chanDataFresh() && hasSide)
		return append(out, a.chanChartControlRect(true, showSides))
	}
	return out
}

func (a *application) chanFavBarMoved() {
	for _, cl := range a.cells {
		cl.repaintData()
	}
	a.refreshAnalysisUI()
}
