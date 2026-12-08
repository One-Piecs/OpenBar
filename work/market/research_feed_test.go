package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResearchFeedHubGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/hub-research-display-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	pin := ResearchFeedPin{SHA256: "60123dc7d719e3896795e8ef477e12f8f3fcfd125e6cab0a26b7bcf2e4a5dce2", SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	now := time.UnixMilli(300000)
	if _, e := NewResearchFeed(raw, pin, now.Add(-time.Millisecond)); !errors.Is(e, ErrResearchBundle) {
		t.Fatal(e)
	}
	f, err := NewResearchFeed(raw, pin, now)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bars, e := f.Klines(ctx, "US:AAPL", "1m", 60000, 1)
	if e != nil || len(bars) != 1 || bars[0].T != 60000 || bars[0].C != 5.5 || bars[0].Finality != FinalityUnknown || f.bundle.Rows[0].Origin.CommitID != 9007199254740993 {
		t.Fatal(bars, e)
	}
	bars[0].C = 99
	raw[0] = 0
	copyRaw := f.BundleBytes()
	copyRaw[0] = 0
	bars, e = f.Klines(ctx, "US:AAPL", "1m", 0, 10)
	if e != nil || bars[0].C != 5.5 || f.BundleBytes()[0] != '{' {
		t.Fatal(bars, e)
	}
	if _, e = f.Klines(ctx, "US:AAPL", "1d", 0, 1); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if _, e = f.Klines(ctx, "US:MSFT", "1m", 0, 1); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if _, e = f.Klines(ctx, "US:AAPL", "1m", 180000, 1); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if e = f.Stream(ctx, "US:AAPL", "1m", nil); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if e = f.Watch(ctx, nil, nil); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if _, e = f.Symbols(ctx); !errors.Is(e, ErrResearchUnavailable) {
		t.Fatal(e)
	}
	if _, e = NewResearchFeed(raw, pin, now); !errors.Is(e, ErrResearchBundle) {
		t.Fatal(e)
	}
	for _, tc := range []struct{ old, new string }{{`"adjustment":"forward"`, `"adjustment":"none"`}, {`"scope":"fixture"`, `"scope":"other"`}, {`"known_at":220000`, `"known_at":250001`}, {`"volume":1`, `"volume":9007199254740992`}, {`"confirmed":null`, `"confirmed":true`}} {
		changed := []byte(strings.Replace(string(f.BundleBytes()), tc.old, tc.new, 1))
		h := sha256.Sum256(changed)
		p := pin
		p.SHA256 = hex.EncodeToString(h[:])
		if _, e = NewResearchFeed(changed, p, now); !errors.Is(e, ErrResearchBundle) {
			t.Fatal(tc, e)
		}
	}
}
