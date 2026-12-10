package main

import "math"

// chanOverlayRange adds the existing Chan callout prices to the chart range.
func (a *application) chanOverlayRange(ind *indicator, s *series, to, displayCount int, lo, hi float64, log bool) (float64, float64) {
	if to == displayCount-1 && chanShowCallouts(ind.Params) {
		addVal := func(v float64) {
			if v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) && (!log || v > 0) {
				lo = min(lo, v)
				hi = max(hi, v)
			}
		}
		if !a.chanShowPlan {
			if a.chanDataFresh() && s.forecast.Status == "ready" {
				if side, ok := a.activeChanForecastSide(s.forecast); ok {
					for _, v := range []float64{side.ZoneLow, side.ZoneHigh, side.TriggerPrice, side.InvalidationPrice, side.Targets[0].Price, side.Targets[1].Price} {
						addVal(v)
					}
				} else {
					if s.forecast.Support != nil {
						addVal(s.forecast.Support.Price)
					}
					if s.forecast.Resistance != nil {
						addVal(s.forecast.Resistance.Price)
					}
				}
			}
		} else if s.planReady {
			side := 0
			if a.chanShort {
				side = 1
			}
			plan := s.plans[side]
			for _, v := range []float64{plan.Stop, plan.EntryLow, plan.EntryHigh, plan.Target1, plan.Target2} {
				addVal(v)
			}
		}
	}
	return lo, hi
}

// drawChanOverlay preserves the raw-bar drawing and callout rules.
func (a *application) drawChanOverlay(cv canvas, ind *indicator, s *series) {
	// Renko bricks do not have a one-to-one mapping to the raw bars
	// used by the Chan analysis, so drawing its indices would misalign.
	if a.set.Chart.Type != "renko" {
		drawChan(cv, &s.structure, ind.Params, func(v float64) string { return formatPrice(v, a.chartDecimals(v)) })
		if chanShowDivergence(ind.Params) {
			drawChanDivergence(cv, s.divergenceSignals)
		}
	}
	display, _ := a.displayBars()
	if cv.to == len(display)-1 && chanShowCallouts(ind.Params) {
		if !a.chanShowPlan {
			a.drawChanForecast(cv, s.forecast, a.chanDataFresh(), s.forecastSnapshot)
		} else if s.planReady {
			side := 0
			if a.chanShort {
				side = 1
			}
			a.drawChanPlan(cv, s.plans[side])
		}
	}
}
