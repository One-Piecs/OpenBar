package main

import "testing"

func TestChanCurrentJudgmentIndependentOfFrozenPricePlan(t *testing.T){
	s,_:=snapshotFixture(t,"long","close-above")
	s.Forecast.ModelVersion="forecast-2.1"
	s.Forecast.Timeframe=chanTimeframeAssessment{Status:"unavailable",Reason:"higher-unavailable",HigherInterval:"5m"}
	draft:=s.Forecast
	draft.Timeframe=chanTimeframeAssessment{Status:"aligned",CurrentDirection:"long",HigherDirection:"long",HigherInterval:"5m",AsOf:60000,HigherAsOf:60000,Reason:"ready"}
	draft.Long.ZoneLow=101.5
	got:=chanDisplayedJudgment(s.Forecast,draft)
	if got.Timeframe.Status!="aligned"||s.Forecast.Timeframe.Status!="unavailable"||s.selectedSide().ZoneLow!=101{
		t.Fatal("live judgment mutated frozen forecast")
	}
	draft.Context.Source="other"
	if chanDisplayedJudgment(s.Forecast,draft).Timeframe.Status!="unavailable"{t.Fatal("mixed feed judgment")}
}

func TestChanForecastCacheHigherInputIdentity(t *testing.T){
	a:=chanForecastCacheKey{higherInput:&chanSnapshotInput{HistoryHash:1}}
	b:=a
	b.higherInput=&chanSnapshotInput{HistoryHash:2}
	if a==b{t.Fatal("corrected higher input cannot invalidate draft")}
}
