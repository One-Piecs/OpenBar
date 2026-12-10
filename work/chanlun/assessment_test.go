package chanlun

import (
	"candle/market"
	"testing"
)

func TestChanAssessmentUsesConfirmedStructure(t *testing.T) {
	bars := make([]market.Bar, 35)
	for i := range bars {
		bars[i].C = 100
	}
	chart := Chart{SegmentZones: []Zone{{Low: 90, High: 95}}, Pens: []Leg{{From: Point{0, 90}, To: Point{1, 100}, Confirmed: true}, {From: Point{1, 100}, To: Point{2, 90}}}, Segments: []Leg{{From: Point{0, 90}, To: Point{1, 100}, Confirmed: true}, {From: Point{1, 100}, To: Point{2, 90}}}}
	got := Assess(bars, chart)
	if got.Long != 87 || got.Factors != [4]int{18, 12, 7, 0} {
		t.Fatalf("assessment %+v", got)
	}
	if got := Assess(bars[:34], chart); got.Long != 50 {
		t.Fatalf("short history %+v", got)
	}
}
