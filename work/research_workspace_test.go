package main

import (
	"context"
	"reflect"
	"testing"

	"candle/lang"

	"github.com/egoist/mygo/ui"
)

func TestResearchWorkspaceOfflineControls(t *testing.T) {
	f, now := researchGeometryFixture(t, false)
	cfg := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	w, err := researchWorkspaceForFeed(context.Background(), f, now, cfg)
	if err != nil {
		t.Fatal(err)
	}
	before := w.report
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	tt := ui.NewTester(w.render, 1024, 720)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Offline research workspace") || !tt.HasText("1 / 2") || !w.chanVisible || !w.waveVisible {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Research next page")
	if w.page != 1 || !tt.HasText("2 / 2") {
		t.Fatal(w.page, tt.Texts())
	}
	if start, end := w.pageRange(); start != 48 || end != 60 {
		t.Fatal(start, end)
	}
	click(t, tt, "Toggle Chan geometry")
	click(t, tt, "Toggle Wave pivots")
	if w.chanVisible || w.waveVisible {
		t.Fatal("layer toggles failed")
	}
	click(t, tt, "Research previous page")
	if w.page != 0 || !reflect.DeepEqual(before, w.report) {
		t.Fatal("display controls changed analysis")
	}
	for _, s := range tt.Texts() {
		if han(s) {
			t.Fatalf("untranslated text: %q", s)
		}
	}
}

func TestResearchWorkspaceMissingClose(t *testing.T) {
	f, now := researchGeometryFixture(t, true)
	w, err := researchWorkspaceForFeed(context.Background(), f, now, researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	tt := ui.NewTester(w.render, 1024, 720)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Wave unavailable: missing reliable close boundary") || !tt.HasText("Fusion (not a signal): Geometry directions not comparable · Pine archive diagnostic matched") || len(w.report.Wave) != 0 {
		t.Fatal(tt.Texts())
	}
}
