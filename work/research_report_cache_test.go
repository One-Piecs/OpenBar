package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"candle/market"
	"candle/research"
)

func TestCachedResearchReportExactReuse(t *testing.T) {
	f, now := researchGeometryFixture(t, false)
	cfg := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	ctx := context.Background()
	dir := t.TempDir()
	cache, err := research.OpenReportCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	build := strings.Repeat("a", 64)
	calls := 0
	compute := func(ctx context.Context, f *market.ResearchFeed, at time.Time, c researchStructureConfig) (researchReport, error) {
		calls++
		return reportResearch(ctx, f, at, c)
	}
	a, err := cachedResearchReport(ctx, f, now, cfg, cache, build, compute)
	if err != nil || calls != 1 {
		t.Fatal(calls, err)
	}
	cache, err = research.OpenReportCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := cachedResearchReport(ctx, f, now.Add(time.Hour), cfg, cache, build, compute)
	if err != nil || calls != 1 || !reflect.DeepEqual(a, b) {
		t.Fatal("cache reuse", calls, err)
	}
	if _, err = cachedResearchReport(ctx, f, now.Add(-time.Millisecond), cfg, cache, build, compute); err == nil || calls != 1 {
		t.Fatal("pre-registration hit", calls, err)
	}
	changed := cfg
	changed.WaveFactor = 0.5000000000000001
	if _, err = cachedResearchReport(ctx, f, now, changed, cache, build, compute); err != nil || calls != 2 {
		t.Fatal("configuration did not invalidate", calls, err)
	}
	if _, err = cachedResearchReport(ctx, f, now, changed, cache, strings.Repeat("b", 64), compute); err != nil || calls != 3 {
		t.Fatal("build did not invalidate", calls, err)
	}
	f2, now2 := researchGeometryFixture(t, true)
	if _, err = cachedResearchReport(ctx, f2, now2, changed, cache, strings.Repeat("b", 64), compute); err != nil || calls != 4 {
		t.Fatal("changed input did not invalidate", calls, err)
	}
	// Even a checksummed record with mismatched report identity must miss.
	frame, err := f.Frame(now)
	if err != nil {
		t.Fatal(err)
	}
	key, err := researchReportKey(frame.Identity, cfg, build)
	if err != nil {
		t.Fatal(err)
	}
	b.Identity.InputID = strings.Repeat("c", 64)
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.Save(key, raw); err != nil {
		t.Fatal(err)
	}
	out, err := cachedResearchReport(ctx, f, now, cfg, cache, build, compute)
	if err != nil || calls != 5 || !reflect.DeepEqual(out, a) {
		t.Fatal("wrong identity adopted", calls, err)
	}
}
