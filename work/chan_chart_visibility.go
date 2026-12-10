package main

// Terminal snapshots remain in the detail/history view but do not reserve
// chart space. Keep this decision shared by rendering, range and VPVR.
func (a *application) chanForecastChartVisible(f chanForecast, fresh bool, snapshot chanForecastSnapshot) bool {
	if !fresh || f.Status != "ready" || snapshot.terminal() {
		return false
	}
	if _, ok := a.activeChanForecastSide(f); ok {
		return true
	}
	return f.Support != nil || f.Resistance != nil
}

func chanPlanChartVisible(p chanPlan) bool {
	return (p.Status == "waiting" || p.Status == "triggered") && p.EntryLow > 0 && p.Stop > 0
}

// chanChartPlan is the common application-side plan selection. A transient
// feed failure hides chart annotations without changing the frozen plan.
func (a *application) chanChartPlan(s *series) (chanPlan, bool) {
	if s == nil || s.chanSeriesState == nil || !s.planReady || !a.chanDataFresh() {
		return chanPlan{}, false
	}
	side := 0
	if a.chanShort {
		side = 1
	}
	p := s.plans[side]
	return p, chanPlanChartVisible(p)
}

func (a *application) chanSeriesCalloutsVisible(s *series) bool {
	if s == nil || s.chanSeriesState == nil {
		return false
	}
	if a.chanShowPlan {
		_, ok := a.chanChartPlan(s)
		return ok
	}
	return a.chanForecastChartVisible(s.forecast, a.chanDataFresh(), s.forecastSnapshot)
}
