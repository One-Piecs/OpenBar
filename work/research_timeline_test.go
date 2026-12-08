package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/market"
)

func researchTimelineFixture(t *testing.T) (string, researchTimelineManifest) {
	t.Helper()
	raw, err := os.ReadFile("market/testdata/hub-research-display-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pin := market.ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	if err = os.WriteFile(filepath.Join(dir, "a.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	// Synthetic replacement: a changed factor basis and later registration.
	next := pin
	next.Basis = "forward-factor-v1:" + strings.Repeat("a", 64)
	changed := []byte(strings.ReplaceAll(strings.ReplaceAll(string(raw), pin.Basis, next.Basis), `"saved_at":300000`, `"saved_at":300001`))
	h := sha256.Sum256(changed)
	next.SHA256 = hex.EncodeToString(h[:])
	if err = os.WriteFile(filepath.Join(dir, "b.json"), changed, 0600); err != nil {
		t.Fatal(err)
	}
	m := researchTimelineManifest{Version: 1, Steps: []researchTimelineStep{{"a.json", pin}, {"b.json", next}}}
	path := filepath.Join(dir, "manifest.json")
	saveResearchTimelineFixture(t, path, m)
	return path, m
}

func saveResearchTimelineFixture(t *testing.T, path string, m researchTimelineManifest) {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestResearchTimelineCLI(t *testing.T) {
	path, m := researchTimelineFixture(t)
	var err error
	var out, repeat bytes.Buffer
	args := []string{"-manifest", path, "-as-of-ms", "300001"}
	ctx := context.Background()
	if err = runResearchPreview(ctx, args, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var v researchTimelineReport
	if err = json.Unmarshal(out.Bytes(), &v); err != nil || v.Mode != "archived_replacements_only" || len(v.Entries) != 2 || v.Entries[0].Replacement != "initial" || v.Entries[1].Replacement != "basis_replacement" || v.Entries[0].Report.AvailableAt != 300000 || v.Entries[1].Report.AvailableAt != 300001 {
		t.Fatal(v, err)
	}
	if err = runResearchPreview(ctx, args, &repeat, io.Discard); err != nil || !bytes.Equal(out.Bytes(), repeat.Bytes()) {
		t.Fatal("timeline bytes changed", err)
	}
	out.Reset()
	if err = runResearchPreview(ctx, append(args, "-bundle", "a.json"), &out, io.Discard); err == nil || out.Len() != 0 {
		t.Fatal("mixed modes", err)
	}
	args[len(args)-1] = "300000"
	if err = runResearchPreview(ctx, args, &out, io.Discard); err == nil || out.Len() != 0 {
		t.Fatal("partial report before second archive", err)
	}
	args[len(args)-1] = "300001"
	m.Steps[0], m.Steps[1] = m.Steps[1], m.Steps[0]
	saveResearchTimelineFixture(t, path, m)
	if err = runResearchPreview(ctx, args, &out, io.Discard); err == nil || out.Len() != 0 {
		t.Fatal("out of order archives", err)
	}
}
