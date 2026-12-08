package market

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResearchAuditHubGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/hub-display-plan-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	digest := "c4c9ce512a095c467376414cc71384d9632c9184023c75572fd9c1c179fb5c71"
	a, err := NewResearchAudit(raw, digest, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = NewResearchAudit(raw, digest, 1); err == nil {
		t.Fatal("wrong length")
	}
	pin := ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	at := time.UnixMilli(300001)
	f, err := LoadResearchFeed("testdata/hub-research-display-v1.json", pin, at)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.Match(0, f)
	if err != nil || first.Reason != "initial" || first.Executed != "full_rebuild" {
		t.Fatal(first, err)
	}
	if _, err = a.Match(1, f); err == nil {
		t.Fatal("wrong archive")
	}
	pin.SHA256 = "72c7eb31731eea5d7e51f9b7c4c84884d5331af401a9e43d7b4bf48f9d7a2ba3"
	pin.SnapshotID = "724da39ae9c579bdb68e86373f3401c4ccd24e4940f2b8e93cc00ca2d7de7894"
	revised, err := LoadResearchFeed("testdata/hub-display-revised-v1.json", pin, at)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Match(1, revised)
	if err != nil || second.Reason != "observations_changed" || a.steps[1].RawPin.CommitID != 9007199254740994 {
		t.Fatal(second, err)
	}
	// Changed input identity or smaller commit pin is invalid even with a newly pinned audit.
	for _, p := range [][2]string{{"f1f0100b7006a580422f812e126cbd26014acda0181f68a771e5b135d6a662c3", strings.Repeat("b", 64)}, {`"commit_id":9007199254740994`, `"commit_id":9007199254740993`}} {
		changed := []byte(strings.ReplaceAll(string(raw), p[0], p[1]))
		h := sha256.Sum256(changed)
		if _, err = NewResearchAudit(changed, digest, 2); err == nil {
			t.Fatal("changed audit admitted")
		}
		b, err := NewResearchAudit(changed, hex.EncodeToString(h[:]), 2)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = b.Match(1, revised); err == nil {
			t.Fatal("wrong identity admitted")
		}
	}
}
