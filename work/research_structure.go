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
	if cfg.WaveATRLength < 2 || cfg.WaveATRLength > 200 || cfg.WaveMinGap < 1 || cfg.WaveMinGap > 20 || math.IsNaN(cfg.WaveFactor) || cfg.WaveFactor < 0.2 || cfg.WaveFactor > 8 {
		return researchStructurePreview{}, market.ErrResearchUnavailable
	}
	f, err := feed.Frame(asOf)
	if err != nil {
		return researchStructurePreview{}, err
	}
	out := researchStructurePreview{Identity: f.Identity, Config: cfg, Version: 1, WaveAlgorithm: wave.AlgorithmVersion, AvailableAt: f.Identity.SavedAt, Chan: analyzeChan(f.Bars, cfg.ChanOld), WaveStatus: "insufficient"}
	wb := make([]wave.Bar, 0, len(f.Bars))
	for i, b := range f.Bars {
		closeAt := f.CloseAt[i]
		// The native Wave detector processes elapsed bars; never supply an
		// inferred close or silently drop an unknown-boundary row.
		if closeAt <= b.T || closeAt-b.T != 60_000 || closeAt > f.Identity.AsOf || (i+1 < len(f.Bars) && closeAt > f.Bars[i+1].T) {
			out.WaveStatus = "missing_close_boundary"
			if err = ctx.Err(); err != nil {
				return researchStructurePreview{}, err
			}
			return out, nil
		}
		label := fmt.Sprintf("%019d", b.T)
		wb = append(wb, wave.Bar{Time: b.T, CloseTime: closeAt, Label: label, PeriodEnd: label, Open: b.O, High: b.H, Low: b.L, Close: b.C, Volume: b.V, HighOn: label, LowOn: label, HighTime: b.T, LowTime: b.T})
	}
	if err = ctx.Err(); err != nil {
		return researchStructurePreview{}, err
	}
	d := wave.DetectWithScale(wb, cfg.WaveFactor, cfg.WaveMinGap, cfg.WaveATRLength, nil, nil, cfg.WaveLogScale)
	if err = ctx.Err(); err != nil {
		return researchStructurePreview{}, err
	}
	for _, p := range d.Pivots {
		out.Wave = append(out.Wave, researchWavePoint{OpenAt: p.EventTime, Price: p.Price, Kind: p.Kind})
	}
	if len(out.Wave) > 0 {
		out.WaveStatus = "reconstructed"
	}
	return out, nil
}
