package market

import (
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestResearchFrameCutoffAndIsolation(t *testing.T) {
	raw, err := os.ReadFile("testdata/hub-research-display-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	pin := ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	now := time.UnixMilli(300000)
	f, err := NewResearchFeed(raw, pin, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Frame(now.Add(-time.Millisecond)); !errors.Is(err, ErrResearchUnavailable) {
		t.Fatal(err)
	}
	a, err := f.Frame(now)
	if err != nil || a.Identity.Pin != pin || a.Identity.Coverage != "unknown" || a.Identity.AsOf != 250000 || a.Identity.SavedAt != 300000 || len(a.Bars) != 1 || a.CloseAt[0] != 120000 || a.KnownAt[0] != 300000 {
		t.Fatal(a, err)
	}
	b, err := f.Frame(now.Add(time.Hour))
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal(b, err)
	}
	a.Bars[0].C = 99
	a.CloseAt[0] = 0
	a.KnownAt[0] = 0
	c, err := f.Frame(now)
	if err != nil || !reflect.DeepEqual(b, c) {
		t.Fatal(c, err)
	}
}
