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
