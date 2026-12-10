package main

import "testing"

func TestChanChartVisibilityStates(t *testing.T) {
	a := testApp()
	snap, _ := snapshotFixture(t, "long", "close-above")
	f := snap.Forecast
	for _, status := range []string{"waiting", "triggered", "invalidated", "target"} {
		snap.Status = status
		want := status == "waiting" || status == "triggered"
		if got := a.chanForecastChartVisible(f, true, snap); got != want {
			t.Fatalf("forecast %s: got %v want %v", status, got, want)
		}
		if a.chanForecastChartVisible(f, false, snap) {
			t.Fatalf("stale forecast %s shown", status)
		}
		p := chanPlan{Status:status, EntryLow:100, Stop:95}
		if got := chanPlanChartVisible(p); got != want {
			t.Fatalf("plan %s: got %v want %v", status, got, want)
		}
	}
	snap.Status, snap.FirstTarget = "triggered", true
	if !a.chanForecastChartVisible(f, true, snap) {
		t.Fatal("first target must not hide active forecast")
	}
	neutral := chanForecast{Status:"ready", Direction:"neutral", Support:&chanForecastLevel{Price:95}}
	if !a.chanForecastChartVisible(neutral,true,chanForecastSnapshot{}) {
		t.Fatal("valid neutral reference level hidden")
	}
	snap.Status = "invalidated"
	if a.chanForecastChartVisible(neutral,true,snap) {
		t.Fatal("terminal record must not fall back to stale support/resistance")
	}
	s := &series{chanSeriesState:&chanSeriesState{planReady:true, plans:[2]chanPlan{{Status:"waiting",EntryLow:100,Stop:95},{Status:"target",EntryLow:100,Stop:105}}}}
	a.chanShowPlan = true
	a.chanShort = false
	if !a.chanSeriesCalloutsVisible(s) { t.Fatal("active long plan hidden") }
	a.chanShort = true
	if a.chanSeriesCalloutsVisible(s) { t.Fatal("terminal short plan shown") }
	a.chanShort = false
	a.err = "offline"
	if a.chanSeriesCalloutsVisible(s) { t.Fatal("stale plan shown") }
	if s.plans[0].Status != "waiting" { t.Fatal("display changed plan state") }
}
