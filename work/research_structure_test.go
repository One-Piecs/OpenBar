package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"candle/market"
)

// Build a synthetic geometric path using the same portable schema as the
// Hub golden. This is a fixture, not an archive authority assertion.
func researchGeometryFixture(t *testing.T, unknownClose bool) (*market.ResearchFeed, time.Time) {
	t.Helper()
	raw, err := os.ReadFile("market/testdata/hub-research-display-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err = json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	const start = int64(60000)
	const n = 60
	end := start + n*60000
	saved := end + 2000
	root["interval"], _ = json.Marshal(map[string]int64{"start_at": start, "end_at": end})
	root["as_of"] = json.RawMessage(strconv.FormatInt(end+1000, 10))
	root["saved_at"] = json.RawMessage(strconv.FormatInt(saved, 10))
	rows := make([]any, 0, n)
	for i := 0; i < n; i++ {
		at := start + int64(i)*60000
		p := 100 + min(i%20, 20-i%20)*5
		var closeAt any = at + 60000
		if unknownClose && i == n-1 {
			closeAt = nil
		}
		b := map[string]any{"open_at": at, "close_at": closeAt, "open": strconv.Itoa(p), "high": strconv.Itoa(p + 1), "low": strconv.Itoa(p - 1), "close": strconv.Itoa(p), "volume": 1, "confirmed": nil}
		o := map[string]any{"bar": b, "received_at": at + 60001, "revision": 1, "commit_id": int64(i + 1)}
		rows = append(rows, map[string]any{"bar": b, "origin": o, "known_at": at + 60001})
	}
	root["rows"], _ = json.Marshal(rows)
	raw, err = json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(raw)
	pin := market.ResearchFeedPin{SHA256: hex.EncodeToString(h[:]), SnapshotID: "a1716098b5ac7c991d12178e4df9093b77332049aa9da1a80325067557a39024", Symbol: "US:AAPL", Scope: "fixture", Basis: "forward-factor-v1:b942b58264309f6403ad876ceaddfe9ed76272e12684a1664569f8aa6c71140f"}
	now := time.UnixMilli(saved)
	f, err := market.NewResearchFeed(raw, pin, now)
	if err != nil {
		t.Fatal(err)
	}
	return f, now
}

func TestResearchStructureNativeGeometry(t *testing.T) {
	f, now := researchGeometryFixture(t, false)
	cfg := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	ctx := context.Background()
	a, err := previewResearchStructure(ctx, f, now, cfg)
	if err != nil || a.Identity.Coverage != "unknown" || a.AvailableAt != now.UnixMilli() || len(a.Chan.pivots) == 0 || len(a.Wave) == 0 || a.WaveStatus != "reconstructed" {
		t.Fatal(a, err)
	}
	frame, err := f.Frame(now)
	if err != nil || !reflect.DeepEqual(a.Chan, analyzeChan(frame.Bars, false)) {
		t.Fatal("Chan engine mismatch", err)
	}
	b, err := previewResearchStructure(ctx, f, now.Add(time.Hour), cfg)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("non-deterministic preview", err)
	}
	if _, err = previewResearchStructure(ctx, f, now.Add(-time.Millisecond), cfg); !errors.Is(err, market.ErrResearchUnavailable) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = previewResearchStructure(cancelled, f, now, cfg); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f2, now := researchGeometryFixture(t, true)
	c, err := previewResearchStructure(ctx, f2, now, cfg)
	if err != nil || c.WaveStatus != "missing_close_boundary" || len(c.Wave) != 0 || !reflect.DeepEqual(c.Chan, a.Chan) || c.Identity == a.Identity {
		t.Fatal(c, err)
	}
}
