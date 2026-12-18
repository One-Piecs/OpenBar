package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

type chanChartControlsState struct {
	id                                  int64
	gen                                 int
	present, levels, sides, plan, short bool
	top, right                          float32
}

func (a *application) mountChanChartControls(k palette, cl *cell, size func() ui.Size) {
	ui.DynamicOn(func() chanChartControlsState {
		a.analysisRevision.Get()
		cl.dataRevision.Get()
		bounds := size()
		var state chanChartControlsState
		a.on(cl, func() {
			for i := range a.indicators {
				ind := &a.indicators[i]
				if ind.Kind != forkChanKind || !a.indShown(ind) {
					continue
				}
				state = chanChartControlsState{id: ind.ID, gen: a.gen, present: true,
					levels: chanShowCallouts(ind.Params), plan: a.chanShowPlan}
				if state.levels {
					if state.plan {
						state.sides, state.short = true, a.chanShort
					} else if a.chanDataFresh() {
						side, ok := a.activeChanForecastSide(a.seriesFor(ind).forecast)
						state.sides, state.short = ok, side.Side == "short"
					}
				}
				at := a.chanChartControlRectFor(ui.Rect{X: a.bounds.X, Y: a.bounds.Y, W: bounds.Width}, state.levels, state.sides)
				state.top, state.right = at.Y-a.bounds.Y, a.bounds.X+bounds.Width-at.X-at.W
				break
			}
		})
		return state
	}, func(state chanChartControlsState) {
		if state.present {
			a.chanChartControls(k, cl, state)
		}
	})
}

func (a *application) chanChartControls(k palette, cl *cell, state chanChartControlsState) {
	onClick := func(fn func(*indicator)) func() {
		return func() {
			a.on(cl, func() {
				if ind := a.indicatorByID(state.id); ind != nil && ind.Kind == forkChanKind && a.indShown(ind) && a.gen == state.gen {
					fn(ind)
				}
			})
		}
	}

	ui.Row().Key("chan-plan-toggle").Style(s.Position(s.Absolute), s.Top(state.top), s.Right(state.right), s.Gap(3)).Children(func() {
		calloutsBtn := ui.ButtonBase().Key("chan-callouts-toggle").Style(s.Padding(5, 10), s.Radius(4), s.Cursor(s.CursorPointer)).
			Label(lang.T("价位")).Tooltip(lang.T("显示或隐藏图表价位标注及缠论价位面板"))
		calloutsColor := k.text
		if state.levels {
			calloutsBtn.Style(s.Background(k.accent))
			calloutsColor = s.Hex("#ffffff")
		} else {
			calloutsBtn.Style(s.Background(k.field))
		}
		calloutsBtn.Children(func() {
			ui.Text(lang.T("价位")).Style(s.FontSize(12), s.TextColor(calloutsColor))
		}).OnClick(onClick(func(ind *indicator) {
			// Preserve the original callout toggle, including its
			// persisted indicator parameter. The dock follows the
			// new visibility on this explicit chart-button action.
			ind.fix()
			if state.levels {
				ind.Params[7] = 0
			} else {
				ind.Params[7] = 1
			}
			a.set.ChanPricePane = !state.levels
			a.save()
			a.chanSelectionChanged()
		}))
		if !state.levels {
			return
		}
		for _, mode := range []struct {
			plan  bool
			label string
		}{{false, "预判"}, {true, "计划"}} {
			selected := state.plan == mode.plan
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
			}).OnClick(onClick(func(_ *indicator) {
				a.chanShowPlan = mode.plan
				a.chanSelectionChanged()
			}))
		}
		if state.sides {
			for _, choice := range []struct {
				short bool
				label string
			}{{false, "做多"}, {true, "做空"}} {
				selected := state.short == choice.short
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
				}).OnClick(onClick(func(_ *indicator) {
					a.chanShort = choice.short
					if !a.chanShowPlan {
						if choice.short {
							a.chanForecastPick = -1
						} else {
							a.chanForecastPick = 1
						}
						a.chanForecastGen = a.gen
					}
					a.chanSelectionChanged()
				}))
			}
		}
	})
}

// chanChartControlRect matches the chart control row's occupied bounds.
func (a *application) chanChartControlRect(showCallouts, showSides bool) ui.Rect {
	return a.chanChartControlRectFor(a.bounds, showCallouts, showSides)
}

func (a *application) chanChartControlRectFor(bounds ui.Rect, showCallouts, showSides bool) ui.Rect {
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
	at := ui.Rect{X: bounds.X + bounds.W - right - width, Y: bounds.Y + 8, W: width, H: 28}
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
		if ind.Kind != forkChanKind || !a.indShown(ind) || !chanShowCallouts(ind.Params) {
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

func (a *application) chanSelectionChanged() {
	a.refreshAnalysisUI()
	a.cell.repaintData()
}
