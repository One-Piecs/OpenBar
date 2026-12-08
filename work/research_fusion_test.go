package main

import (
	"context"
	"reflect"
	"testing"
)

func TestResearchFusionArchivePineParity(t *testing.T) {
	f, now := researchGeometryFixture(t, false)
	cfg := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	report, err := reportResearch(context.Background(), f, now, cfg)
	if err != nil || report.PineArchive == nil || report.PineArchive.Mode != "archived_geometry" || report.PineArchive.AvailableAt != now.UnixMilli() {
		t.Fatal(report, err)
	}
	p := report.PineArchive
	if !reflect.DeepEqual(p.ChanDirection, report.Fusion.Chan.Direction) || !reflect.DeepEqual(p.WaveDirection, report.Fusion.Wave.Direction) || !reflect.DeepEqual(p.FusionCode, report.Fusion.Code) {
		t.Fatal("Pine archive parity", report)
	}
	if n := len(report.Pens); n > 0 && report.Fusion.Chan.Leg != nil {
		l := report.Pens[n-1]
		if report.Fusion.Chan.Leg.From.OpenAt != l.From.OpenAt || report.Fusion.Chan.Leg.To.OpenAt != l.To.OpenAt {
			t.Fatal("Chan endpoints changed")
		}
	}
	f, now = researchGeometryFixture(t, true)
	report, err = reportResearch(context.Background(), f, now, cfg)
	if err != nil || report.WaveStatus != "missing_close_boundary" || report.Fusion.Relation != "unavailable" || report.Fusion.Wave.Direction != nil || report.PineArchive == nil || report.PineArchive.WaveDirection != nil || report.PineArchive.FusionCode != nil {
		t.Fatal(report, err)
	}
}
