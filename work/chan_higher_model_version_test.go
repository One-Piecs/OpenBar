package main

import "testing"

func TestChanHigherRuleModelCohortsRemainSeparate(t *testing.T) {
	old, bars := snapshotFixture(t, "long", "close-above")
	old.Forecast.ModelVersion = "forecast-2.1"
	old.Forecast.AnalysisVersion = chanAnalysisRuleVersion
	old.Forecast.ParamVersion = chanForecastParamVersion
	old.Forecast.Regime.Version = "wilder-adx14-v1"
	current := old
	current.Forecast.ModelVersion = chanForecastModelVersion
	current.Created++
	if current.Forecast.ModelVersion != "forecast-2.2" || !old.valid() || !current.valid() {
		t.Fatal("old or current model snapshot rejected")
	}
	if chanForecastCohort(old) == chanForecastCohort(current) ||
		chanDirectionVersion(old.Forecast) == chanDirectionVersion(current.Forecast) ||
		len(chanForecastCohorts([]chanForecastSnapshot{old, current})) != 2 {
		t.Fatal("model cohorts mixed")
	}
	before := old.selectedSide()
	old.resume(bars)
	if old.Forecast.ModelVersion != "forecast-2.1" || old.selectedSide().ZoneLow != before.ZoneLow ||
		old.selectedSide().InvalidationPrice != before.InvalidationPrice || old.selectedSide().Targets != before.Targets {
		t.Fatal("legacy frozen geometry or model rewritten")
	}
}
