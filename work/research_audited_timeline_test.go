package main

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"candle/market"
)

func TestAuditedResearchTimelineExecution(t *testing.T) {
	abs := func(name string) string {
		t.Helper()
		p, err := filepath.Abs(filepath.Join("market", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pin := market.ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	next := pin
	next.SHA256 = "72c7eb31731eea5d7e51f9b7c4c84884d5331af401a9e43d7b4bf48f9d7a2ba3"
	next.SnapshotID = "724da39ae9c579bdb68e86373f3401c4ccd24e4940f2b8e93cc00ca2d7de7894"
	m := researchTimelineManifest{
		Version: 2, AuditPath: abs("hub-display-plan-v2.json"),
		AuditSHA256: "c4c9ce512a095c467376414cc71384d9632c9184023c75572fd9c1c179fb5c71",
		Steps: []researchTimelineStep{{abs("hub-research-display-v1.json"), pin}, {abs("hub-display-revised-v1.json"), next}},
	}
	path := filepath.Join(t.TempDir(), "manifest.json")
	saveResearchTimelineFixture(t, path, m)
	opts := researchOptions{Manifest: path, AsOf: time.UnixMilli(300001), Config: researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}}
	ctx := context.Background()
	v, err := reportResearchTimeline(ctx, path, opts.AsOf, opts.Config)
	if err != nil || v.Version != 2 || len(v.Entries) != 2 || v.Entries[0].Audit == nil || v.Entries[1].Audit == nil || v.Entries[1].Audit.Reason != "observations_changed" || v.Entries[1].Audit.Executed != "full_rebuild" || v.Entries[0].Report.Identity.InputID == v.Entries[1].Report.Identity.InputID {
		t.Fatal(v, err)
	}
	w, err := newResearchWorkspaceTimeline(ctx, opts)
	if err != nil || len(w.entries) != 2 || !reflect.DeepEqual(w.entries[1].view.audit, v.Entries[1].Audit) || !reflect.DeepEqual(w.entries[1].view.report, v.Entries[1].Report) {
		t.Fatal(w, err)
	}
	// Invalid audit cannot fall back to ordinary unaudited replay.
	m.AuditSHA256 = ""
	saveResearchTimelineFixture(t, path, m)
	var out bytes.Buffer
	if err = runResearchPreview(ctx, []string{"-manifest", path, "-as-of-ms", "300001"}, &out, &out); err == nil || out.Len() != 0 {
		t.Fatal("unaudited fallback", err)
	}
	if bad, err := newResearchWorkspaceTimeline(ctx, opts); err == nil || bad != nil {
		t.Fatal("partial workspace", err)
	}
}
