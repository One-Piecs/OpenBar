package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"candle/market"
	"candle/research"
	"candle/wave"
)

func researchReportKey(id market.ResearchIdentity, cfg researchStructureConfig, build string) (string, error) {
	// The full identity includes the exact portable bytes and availability.
	raw, err := json.Marshal(struct {
		Version int
		Build string
		WaveAlgorithm string
		Identity market.ResearchIdentity
		Config researchStructureConfig
	}{2, build, wave.AlgorithmVersion, id, cfg})
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

type researchReportCompute func(context.Context, *market.ResearchFeed, time.Time, researchStructureConfig) (researchReport, error)

// cachedResearchReport always validates the original feed and cutoff first.
// The private cache is disposable, and never used as source evidence.
func cachedResearchReport(ctx context.Context, feed *market.ResearchFeed, asOf time.Time, cfg researchStructureConfig, cache *research.ReportCache, build string, compute researchReportCompute) (researchReport, error) {
	if err := ctx.Err(); err != nil {
		return researchReport{}, err
	}
	frame, err := feed.Frame(asOf)
	if err != nil {
		return researchReport{}, err
	}
	key, err := researchReportKey(frame.Identity, cfg, build)
	if err != nil {
		return researchReport{}, err
	}
	valid := func(r researchReport) bool {
		return r.Version == 2 && r.Mode == "retrospective_geometry_only" && r.Identity == frame.Identity && r.Config == cfg && r.WaveAlgorithm == wave.AlgorithmVersion && r.AvailableAt == frame.Identity.SavedAt && r.BarCount == len(frame.Bars)
	}
	raw, hit, err := cache.Load(key)
	if err != nil {
		return researchReport{}, err
	}
	if hit {
		var out researchReport
		if json.Unmarshal(raw, &out) == nil && valid(out) {
			canonical, e := json.Marshal(out)
			if e == nil && bytes.Equal(raw, canonical) {
				if err = ctx.Err(); err != nil {
					return researchReport{}, err
				}
				return out, nil
			}
		}
	}
	out, err := compute(ctx, feed, asOf, cfg)
	if err != nil {
		return researchReport{}, err
	}
	if !valid(out) {
		return researchReport{}, market.ErrResearchUnavailable
	}
	raw, err = json.Marshal(out)
	if err != nil {
		return researchReport{}, err
	}
	if err = ctx.Err(); err != nil {
		return researchReport{}, err
	}
	if err = cache.Save(key, raw); err != nil {
		return researchReport{}, err
	}
	return out, nil
}
