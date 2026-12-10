package main

import (
	"candle/market"
	"testing"
)

func TestChanAssessmentUsesConfirmedStructure(t *testing.T) {
	bars := make([]market.Bar, 35)
	for i := range bars {
		bars[i].C = 100
	}
	chart := chanChart{SegmentZones: []chanZone{{Low: 90, High: 95}}, Pens: []chanLeg{{From: chanPoint{Index: 0, Price: 90}, To: chanPoint{Index: 1, Price: 100}, Confirmed: true}, {From: chanPoint{Index: 1, Price: 100}, To: chanPoint{Index: 2, Price: 90}}}, Segments: []chanLeg{{From: chanPoint{Index: 0, Price: 90}, To: chanPoint{Index: 1, Price: 100}, Confirmed: true}, {From: chanPoint{Index: 1, Price: 100}, To: chanPoint{Index: 2, Price: 90}}}}
	got := assessChan(bars, chart)
	if got.Long != 87 || got.Factors != [4]int{18, 12, 7, 0} {
		t.Fatalf("assessment %+v", got)
	}
	if got := assessChan(bars[:34], chart); got.Long != 50 {
		t.Fatalf("short history %+v", got)
	}
}
