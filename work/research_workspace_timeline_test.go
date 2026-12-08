package main

import (
	"context"
	"reflect"
	"testing"
	"time"

	"candle/lang"

	"github.com/egoist/mygo/ui"
)

func TestResearchWorkspaceTimelineReplacement(t *testing.T) {
	path, manifest := researchTimelineFixture(t)
	opts := researchOptions{Manifest: path, AsOf: time.UnixMilli(300001), Config: researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}}
	ctx := context.Background()
	w, err := newResearchWorkspaceTimeline(ctx, opts)
	if err != nil || len(w.entries) != 2 || w.entries[1].replacement != "basis_replacement" {
		t.Fatal(w, err)
	}
	cli, err := reportResearchTimeline(ctx, path, opts.AsOf, opts.Config)
	if err != nil || !reflect.DeepEqual(w.entries[0].view.report, cli.Entries[0].Report) || !reflect.DeepEqual(w.entries[1].view.report, cli.Entries[1].Report) {
		t.Fatal("CLI and workspace differ", err)
	}
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	tt := ui.NewTester(w.render, 1120, 800)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Archive 1 / 2") || !tt.HasText("Initial archive") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Toggle Chan geometry")
	click(t, tt, "Next archive")
	if w.active != 1 || !tt.HasText("Archive 2 / 2") || !tt.HasText("Adjustment basis replaced · fully recomputed") || !w.entries[1].view.chanVisible {
		t.Fatal(w.active, tt.Texts())
	}
	click(t, tt, "Previous archive")
	if w.active != 0 || w.entries[0].view.chanVisible || !reflect.DeepEqual(w.entries[0].view.report, cli.Entries[0].Report) {
		t.Fatal("archive state mixed")
	}
	early := opts
	early.AsOf = time.UnixMilli(300000)
	if bad, err := newResearchWorkspaceTimeline(ctx, early); err == nil || bad != nil {
		t.Fatal("partial workspace opened", err)
	}
	manifest.Steps[0], manifest.Steps[1] = manifest.Steps[1], manifest.Steps[0]
	saveResearchTimelineFixture(t, path, manifest)
	if bad, err := newResearchWorkspaceTimeline(ctx, opts); err == nil || bad != nil {
		t.Fatal("out of order workspace opened", err)
	}
}
