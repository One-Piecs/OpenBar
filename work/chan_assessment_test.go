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
	chart := chanChart{segmentZones: []chanZone{{low: 90, high: 95}}, pens: []chanLeg{{from: chanPoint{0, 90}, to: chanPoint{1, 100}, confirmed: true}, {from: chanPoint{1, 100}, to: chanPoint{2, 90}}}, segments: []chanLeg{{from: chanPoint{0, 90}, to: chanPoint{1, 100}, confirmed: true}, {from: chanPoint{1, 100}, to: chanPoint{2, 90}}}}
	got := assessChan(bars, chart)
	if got.Long != 87 || got.Factors != [4]int{18, 12, 7, 0} {
		t.Fatalf("assessment %+v", got)
	}
	if got := assessChan(bars[:34], chart); got.Long != 50 {
		t.Fatalf("short history %+v", got)
	}
}
