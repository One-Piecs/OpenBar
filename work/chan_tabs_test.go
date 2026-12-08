package main

import "testing"

func TestChanReplayAndDirectionRemainCellLocalAcrossTabs(t *testing.T) {
	a:=testApp()
	defer a.close()
	first:=a.activeCell()
	first.chanForecastPick,first.chanForecastGen=-1,first.gen
	first.replay.active=true
	s:=&series{forecastPreferred:"short",forecastReplay:map[string]chanForecastSnapshot{"first":{}}}
	first.series=map[int64]*series{1:s}
	a.newTab()
	second:=a.activeCell()
	if second==first||second.replay.active||second.chanForecastPick!=0||second.series[1]==s{
		t.Fatal("new tab inherited first tab's Chan runtime")
	}
	second.chanForecastPick,second.chanForecastGen=1,second.gen
	second.series=map[int64]*series{1:{forecastPreferred:"long",forecastReplay:map[string]chanForecastSnapshot{"second":{}}}}
	a.showTab(0)
	if a.activeCell()!=first||!a.replay.active||a.chanForecastPick!=-1||a.series[1]!=s||
		a.series[1].forecastPreferred!="short"||len(a.series[1].forecastReplay)!=1 {
		t.Fatal("first tab lost its Chan runtime")
	}
	a.showTab(1)
	if a.activeCell()!=second||a.replay.active||a.chanForecastPick!=1||
		a.series[1].forecastPreferred!="long"||len(a.series[1].forecastReplay)!=1{
		t.Fatal("second tab inherited first tab's replay state")
	}
}
