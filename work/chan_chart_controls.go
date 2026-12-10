package main

import (
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func (a *application) chanChartControls(c *ui.Context, k palette) {
	// Keep the Chan buttons above chart legend input targets in a narrow plot.
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind != "chan" || ind.Hidden {
			continue
		}
		series := a.seriesFor(ind)
		fresh := a.chanDataFresh()
		activeSide, hasForecastSide := a.activeChanForecastSide(series.forecast)
		showCallouts := chanShowCallouts(ind.Params)
		showSides := showCallouts && (a.chanShowPlan || (fresh && hasForecastSide))
		top := float32(8) // under the bar of favorite tools when that sits here
		toggleW := float32(60)
		if showCallouts {
			toggleW = 165
			if showSides {
				toggleW = 275
			}
		}
		at := ui.Rect{X: a.bounds.X + a.bounds.W - axisW - 12 - toggleW, Y: a.bounds.Y + top, W: toggleW, H: 28}
		if f := a.favRect(); meets(at, f) {
			top = f.Y + f.H + 6 - a.bounds.Y
		}
		ui.Row(c.Key("chan-plan-toggle")).Absolute().Top(top).Right(axisW + 12).Gap(3).Children(func() {
			calloutsBtn := ui.ButtonBase(c.Key("chan-callouts-toggle")).Padding(5, 10).Radius(4).Cursor(ui.CursorPointer).
				Label(lang.T("价位")).Tooltip(lang.T("显示或隐藏图表价位标注及缠论价位面板"))
			calloutsColor := k.text
			if showCallouts {
				calloutsBtn.Background(k.accent)
				calloutsColor = ui.Hex("#ffffff")
			} else {
				calloutsBtn.Background(k.field)
			}
			if calloutsBtn.Children(func() { ui.Text(c, lang.T("价位")).FontSize(12).TextColor(calloutsColor) }).Clicked() {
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
				c.Invalidate()
			}
			if !showCallouts {
				return
			}
			for _, mode := range []struct {
				plan  bool
				label string
			}{{false, "预判"}, {true, "计划"}} {
				selected := a.chanShowPlan == mode.plan
				button := ui.ButtonBase(c.Key("chan-mode-"+mode.label)).Padding(5, 10).Radius(4).Cursor(ui.CursorPointer).Label(lang.T(mode.label))
				if selected {
					button.Background(k.accent)
				} else {
					button.Background(k.field)
				}
				color := k.text
				if selected {
					color = ui.Hex("#ffffff")
				}
				if button.Children(func() { ui.Text(c, lang.T(mode.label)).FontSize(12).TextColor(color) }).Clicked() {
					a.chanShowPlan = mode.plan
				}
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
					button := ui.ButtonBase(c.Key("chan-chart-"+choice.label)).Padding(5, 10).Radius(4).Cursor(ui.CursorPointer).Label(lang.T(choice.label))
					if selected {
						if choice.short {
							button.Background(ui.Hex("#c33549"))
						} else {
							button.Background(ui.Hex("#087c67"))
						}
					} else {
						button.Background(k.field)
					}
					color := k.text
					if selected {
						color = ui.Hex("#ffffff")
					}
					if button.Children(func() { ui.Text(c, lang.T(choice.label)).FontSize(12).TextColor(color) }).Clicked() {
						a.chanShort = choice.short
						if !a.chanShowPlan {
							if choice.short {
								a.chanForecastPick = -1
							} else {
								a.chanForecastPick = 1
							}
							a.chanForecastGen = a.gen
						}
					}
				}
			}
		})
		break
	}
}
