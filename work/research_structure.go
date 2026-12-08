package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"candle/market"
	"candle/wave"
)

// researchStructureConfig pins the exact local geometry parameters, without
// borrowing the live indicator settings or rounding a floating-point hash.
type researchStructureConfig struct {
	ChanOld       bool
	WaveATRLength int
	WaveMinGap    int
	WaveFactor    float64
	WaveLogScale  bool
}

type researchWavePoint struct {
	OpenAt int64
	Price  float64
	Kind   int
}

// researchStructurePreview is a retrospective, non-actionable geometry result.
// Native Chan confirmation indices and Wave pivot geometry are reconstructed,
// not evidence that these structures were available at their historical bars.
// Never use this type in the live indicator, alert or paper-account pipeline.
type researchStructurePreview struct {
	Identity      market.ResearchIdentity
	Config        researchStructureConfig
	Version       int
	WaveAlgorithm string
	AvailableAt   int64
	Chan          chanChart
	Wave          []researchWavePoint
	WaveStatus    string
}

// previewResearchStructure runs the native Chan geometry and Wave ATR detector
// independently over one immutable frame. No higher timeframe is invented.
func previewResearchStructure(ctx context.Context, feed *market.ResearchFeed, asOf time.Time, cfg researchStructureConfig) (researchStructurePreview, error) {
	if err := ctx.Err(); err != nil {
		return researchStructurePreview{}, err
	}
	if !validResearchGeometryConfig(cfg) {
		return researchStructurePreview{}, market.ErrResearchUnavailable
	}
	f, err := feed.Frame(asOf)
	if err != nil {
		return researchStructurePreview{}, err
	}
	chanResult, points, status, err := nativeResearchGeometry(ctx, f.Bars, f.CloseAt, f.Identity.AsOf, cfg)
	if err != nil {
		return researchStructurePreview{}, err
	}
	return researchStructurePreview{Identity: f.Identity, Config: cfg, Version: 1, WaveAlgorithm: wave.AlgorithmVersion, AvailableAt: f.Identity.SavedAt, Chan: chanResult, Wave: points, WaveStatus: status}, nil
}

func validResearchGeometryConfig(cfg researchStructureConfig) bool {
	return cfg.WaveATRLength >= 2 && cfg.WaveATRLength <= 200 && cfg.WaveMinGap >= 1 && cfg.WaveMinGap <= 20 && !math.IsNaN(cfg.WaveFactor) && cfg.WaveFactor >= 0.2 && cfg.WaveFactor <= 8
}

// nativeResearchGeometry is a shared numerical kernel, not an archive or
// live provenance adapter. Cancellation is checked between native stages.
func nativeResearchGeometry(ctx context.Context, bars []market.Bar, closeAt []int64, asOf int64, cfg researchStructureConfig) (chanChart, []researchWavePoint, string, error) {
	if err := ctx.Err(); err != nil {
		return chanChart{}, nil, "", err
	}
	if !validResearchGeometryConfig(cfg) || len(bars) != len(closeAt) {
		return chanChart{}, nil, "", market.ErrResearchUnavailable
	}
	chanResult := analyzeChan(bars, cfg.ChanOld)
	if err := ctx.Err(); err != nil {
		return chanChart{}, nil, "", err
	}
	wb := make([]wave.Bar, 0, len(bars))
	for i, b := range bars {
		end := closeAt[i]
		if end <= b.T || end-b.T != 60_000 || end > asOf || (i+1 < len(bars) && end > bars[i+1].T) {
			return chanResult, nil, "missing_close_boundary", ctx.Err()
		}
		label := fmt.Sprintf("%019d", b.T)
		wb = append(wb, wave.Bar{Time: b.T, CloseTime: end, Label: label, PeriodEnd: label, Open: b.O, High: b.H, Low: b.L, Close: b.C, Volume: b.V, HighOn: label, LowOn: label, HighTime: b.T, LowTime: b.T})
	}
	if err := ctx.Err(); err != nil {
		return chanChart{}, nil, "", err
	}
	d := wave.DetectWithScale(wb, cfg.WaveFactor, cfg.WaveMinGap, cfg.WaveATRLength, nil, nil, cfg.WaveLogScale)
	if err := ctx.Err(); err != nil {
		return chanChart{}, nil, "", err
	}
	var points []researchWavePoint
	for _, p := range d.Pivots {
		points = append(points, researchWavePoint{OpenAt: p.EventTime, Price: p.Price, Kind: p.Kind})
	}
	status := "insufficient"
	if len(points) > 0 {
		status = "reconstructed"
	}
	return chanResult, points, status, nil
}
