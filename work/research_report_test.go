package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"testing"
	"time"
)

func TestResearchReportNativeMapping(t *testing.T) {
	f, now := researchGeometryFixture(t, false)
	cfg := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	ctx := context.Background()
	a, err := reportResearch(ctx, f, now, cfg)
	if err != nil || a.Mode != "retrospective_geometry_only" || a.BarCount != 60 || len(a.Pivots) == 0 || len(a.Wave) == 0 || a.AvailableAt != now.UnixMilli() {
		t.Fatal(a, err)
	}
	frame, err := f.Frame(now)
	if err != nil {
		t.Fatal(err)
	}
	native := analyzeChan(frame.Bars, false)
	if len(a.Pivots) != len(native.pivots) || len(a.Pens) != len(native.pens) || len(a.Segments) != len(native.segments) || len(a.PenZones) != len(native.penZones) || len(a.SegmentZones) != len(native.segmentZones) {
		t.Fatal("native geometry mismatch")
	}
	for i, p := range a.Pivots {
		v := native.pivots[i]
		if p.Point.OpenAt != frame.Bars[v.i].T || p.Point.Price != v.price || p.Top != v.top {
			t.Fatal(p, v)
		}
	}
	b, err := reportResearch(ctx, f, now.Add(time.Hour), cfg)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("non-deterministic report", err)
	}
}

func TestResearchPreviewCLI(t *testing.T) {
	args := []string{
		"-bundle", "market/testdata/hub-research-display-v1.json",
		"-sha256", "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2",
		"-snapshot", "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024",
		"-symbol", "US:AAPL", "-scope", "fixture",
		"-basis", "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f",
		"-as-of-ms", "300000",
	}
	var a, b bytes.Buffer
	ctx := context.Background()
	if err := runResearchPreview(ctx, args, &a, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := runResearchPreview(ctx, args, &b, io.Discard); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("report bytes changed", err)
	}
	var report researchReport
	if err := json.Unmarshal(a.Bytes(), &report); err != nil || report.BarCount != 1 || report.AvailableAt != 300000 || report.Identity.Coverage != "unknown" || report.WaveStatus != "insufficient" {
		t.Fatal(report, err)
	}
	args[len(args)-1] = "299999"
	b.Reset()
	if err := runResearchPreview(ctx, args, &b, io.Discard); err == nil || b.Len() != 0 {
		t.Fatal("pre-registration report emitted", err)
	}
}
