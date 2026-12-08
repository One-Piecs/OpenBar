package market

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadResearchFeedFile(t *testing.T) {
	pin := ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	now := time.UnixMilli(300000)
	f, err := LoadResearchFeed("testdata/hub-research-display-v1.json", pin, now)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err = LoadResearchFeed(dir, pin, now); !errors.Is(err, ErrResearchBundle) {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bundle.json")
	if err = os.WriteFile(path, f.BundleBytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadResearchFeed(path, pin, now.Add(-time.Millisecond)); !errors.Is(err, ErrResearchBundle) {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate(maxResearchBundle + 1)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	if _, err = LoadResearchFeed(path, pin, now); !errors.Is(err, ErrResearchBundle) {
		t.Fatal(err)
	}
}
