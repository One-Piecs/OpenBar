package main

import (
	"strings"
	"testing"
)

func TestChanStatsFriendlyLabelsKeepCohortsDistinct(t *testing.T){
	const current="forecast-2.1 / chan-v1 / chan-atr14-v1 / wilder-adx14-v1 / forecast-events-1"
	const legacy="forecast-2.1 / chan-v1 / chan-atr14-v1 / wilder-adx14-v1 / legacy-partial"
	const direction="direction-forward-12-v1 / forecast-2.1 / chan-v1 / chan-atr14-v1 / wilder-adx14-v1"
	if chanLegacyJournalVersion(current)||!chanLegacyJournalVersion(legacy)||chanLegacyJournalVersion(direction){t.Fatal("legacy classification incorrect")}
	a,b,c:=chanStatsGroupLabel(current,1,false),chanStatsGroupLabel(legacy,2,false),chanStatsGroupLabel(direction,1,true)
	for _,label:=range []string{a,b,c}{
		if !strings.Contains(label,"2.1")||strings.Contains(label,"chan-v1")||strings.Contains(label,"forecast-"){t.Fatalf("unfriendly label %q",label)}
	}
	if a==b||a==chanStatsGroupLabel(current,2,false){t.Fatal("cohort labels collide")}
	if got:=chanStatsGroupLabel("unknown-protocol",1,true);strings.Contains(got,"unknown-protocol"){t.Fatal("internal protocol exposed")}
}

func TestChanReadableDetailLabels(t *testing.T) {
	for _,tc:=range []struct{raw,label string}{
		{"inconsistent-ohlc",chanMinuteReviewLabel(chanMinuteEvidence{Status:"inconsistent-ohlc"})},
		{"same-minute",chanMinuteReviewLabel(chanMinuteEvidence{Status:"same-minute"})},
		{"gap-stop",chanMinuteReviewLabel(chanMinuteEvidence{Status:"minute",Reason:"gap-stop"})},
		{"missing-minutes",chanMinuteReviewLabel(chanMinuteEvidence{Status:"missing-minutes"})},
		{"unknown-internal",chanMinuteReviewLabel(chanMinuteEvidence{Status:"unknown-internal"})},
		{"pinned-hub-history",chanValidationHigherMethodText("pinned-hub-history")},
		{"complete-primary-aggregation",chanValidationHigherMethodText("complete-primary-aggregation")},
	} {
		if tc.label==""||strings.Contains(tc.label,tc.raw){t.Fatalf("raw internal code exposed: %q",tc.label)}
	}
	const v21="forecast-2.1 / chan-v1 / chan-atr14-v1 / wilder-adx14-v1 / forecast-events-1"
	const v22="forecast-2.2 / chan-v1 / chan-atr14-v1 / wilder-adx14-v1 / forecast-events-1"
	if chanStatsGroupLabel(v21,1,false)==chanStatsGroupLabel(v22,2,false){t.Fatal("model labels mixed")}
}
