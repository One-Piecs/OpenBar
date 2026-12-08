package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"time"

	"candle/market"
	"candle/research"
)

type researchReportPoint struct {
	OpenAt int64   `json:"open_at"`
	Price  float64 `json:"price"`
}
type researchReportPivot struct {
	Point researchReportPoint `json:"point"`
	Top   bool                `json:"top"`
}
type researchReportLeg struct {
	From researchReportPoint `json:"from"`
	To   researchReportPoint `json:"to"`
}
type researchReportZone struct {
	Start int64   `json:"start_at"`
	End   int64   `json:"end_at"` // last contributing open label, not exclusive interval
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}
type researchReport struct {
	Version       int                     `json:"version"`
	Mode          string                  `json:"mode"`
	Identity      market.ResearchIdentity `json:"identity"`
	Config        researchStructureConfig `json:"config"`
	WaveAlgorithm string                  `json:"wave_algorithm"`
	AvailableAt   int64                   `json:"available_at"`
	BarCount      int                     `json:"bar_count"`
	Pivots        []researchReportPivot   `json:"chan_pivots"`
	Pens          []researchReportLeg     `json:"chan_pens"`
	Segments      []researchReportLeg     `json:"chan_segments"`
	PenZones      []researchReportZone    `json:"chan_pen_zones"`
	SegmentZones  []researchReportZone    `json:"chan_segment_zones"`
	Wave          []researchWavePoint     `json:"wave_pivots"`
	WaveStatus    string                  `json:"wave_status"`
	Fusion        research.Comparison     `json:"fusion"`
	PineArchive   *researchArchivePine    `json:"pine_archive"`
}

// reportResearch binds geometry to its exact source frame. No historical
// signal availability or provider finality is asserted by these coordinates.
func reportResearch(ctx context.Context, feed *market.ResearchFeed, asOf time.Time, cfg researchStructureConfig) (researchReport, error) {
	p, err := previewResearchStructure(ctx, feed, asOf, cfg)
	if err != nil {
		return researchReport{}, err
	}
	f, err := feed.Frame(asOf)
	if err != nil || f.Identity != p.Identity {
		return researchReport{}, market.ErrResearchUnavailable
	}
	out := researchReport{
		Version: 2, Mode: "retrospective_geometry_only", Identity: p.Identity, Config: p.Config,
		WaveAlgorithm: p.WaveAlgorithm, AvailableAt: p.AvailableAt, BarCount: len(f.Bars),
		Pivots: []researchReportPivot{}, Pens: []researchReportLeg{}, Segments: []researchReportLeg{},
		PenZones: []researchReportZone{}, SegmentZones: []researchReportZone{},
		Wave: append([]researchWavePoint{}, p.Wave...), WaveStatus: p.WaveStatus,
	}
	point := func(x chanPoint) (researchReportPoint, bool) {
		if x.i < 0 || x.i >= len(f.Bars) {
			return researchReportPoint{}, false
		}
		return researchReportPoint{f.Bars[x.i].T, x.price}, true
	}
	for _, v := range p.Chan.pivots {
		x, ok := point(v.chanPoint)
		if !ok {
			return researchReport{}, market.ErrResearchUnavailable
		}
		out.Pivots = append(out.Pivots, researchReportPivot{x, v.top})
	}
	legs := func(dst *[]researchReportLeg, src []chanLeg) bool {
		for _, v := range src {
			a, aOK := point(v.from)
			b, bOK := point(v.to)
			if !aOK || !bOK {
				return false
			}
			*dst = append(*dst, researchReportLeg{a, b})
		}
		return true
	}
	zones := func(dst *[]researchReportZone, src []chanZone) bool {
		for _, v := range src {
			if v.first < 0 || v.last < v.first || v.last >= len(f.Bars) {
				return false
			}
			*dst = append(*dst, researchReportZone{f.Bars[v.first].T, f.Bars[v.last].T, v.low, v.high})
		}
		return true
	}
	if !legs(&out.Pens, p.Chan.pens) || !legs(&out.Segments, p.Chan.segments) || !zones(&out.PenZones, p.Chan.penZones) || !zones(&out.SegmentZones, p.Chan.segmentZones) {
		return researchReport{}, market.ErrResearchUnavailable
	}
	if err = attachResearchFusion(ctx, &out, f); err != nil {
		return researchReport{}, err
	}
	return out, nil
}

type researchOptions struct {
	Path, Manifest string
	ReportCacheDir string
	Pin            market.ResearchFeedPin
	AsOf           time.Time
	Config         researchStructureConfig
}

func parseResearchOptions(ctx context.Context, args []string, stderr io.Writer) (researchOptions, error) {
	fs := flag.NewFlagSet("research", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("bundle", "", "trusted local display bundle path")
	manifest := fs.String("manifest", "", "trusted local timeline manifest (instead of bundle and pin)")
	cacheDir := fs.String("report-cache-dir", "", "optional private single-report cache directory (CLI only)")
	var pin market.ResearchFeedPin
	fs.StringVar(&pin.SHA256, "sha256", "", "independently pinned file SHA-256")
	fs.StringVar(&pin.SnapshotID, "snapshot", "", "pinned snapshot ID")
	fs.StringVar(&pin.Symbol, "symbol", "", "OpenBar symbol")
	fs.StringVar(&pin.Scope, "scope", "", "pinned data scope")
	fs.StringVar(&pin.Basis, "basis", "", "pinned forward basis")
	cutoff := fs.Int64("as-of-ms", 0, "explicit evaluation cutoff (Unix ms)")
	var cfg researchStructureConfig
	fs.BoolVar(&cfg.ChanOld, "chan-old", false, "old Chan pen rule")
	fs.IntVar(&cfg.WaveATRLength, "wave-atr", 14, "Wave ATR length")
	fs.IntVar(&cfg.WaveMinGap, "wave-gap", 2, "Wave minimum gap")
	fs.Float64Var(&cfg.WaveFactor, "wave-factor", 1.8, "Wave ATR multiplier")
	fs.BoolVar(&cfg.WaveLogScale, "wave-log", false, "Wave log price scale")
	if err := fs.Parse(args); err != nil {
		return researchOptions{}, err
	}
	if (*path == "" && *manifest == "") || (*manifest != "" && (*path != "" || pin != (market.ResearchFeedPin{}) || *cacheDir != "")) || *cutoff <= 0 || *cutoff > time.Now().UnixMilli() || fs.NArg() != 0 {
		return researchOptions{}, market.ErrResearchUnavailable
	}
	if err := ctx.Err(); err != nil {
		return researchOptions{}, err
	}
	return researchOptions{Path: *path, Manifest: *manifest, ReportCacheDir: *cacheDir, Pin: pin, AsOf: time.UnixMilli(*cutoff), Config: cfg}, nil
}

// runResearchPreview is an explicit local CLI workspace entry. It does not
// construct an application, subscribe to feeds, or touch saved live settings.
func runResearchPreview(ctx context.Context, args []string, out, stderr io.Writer) error {
	opts, err := parseResearchOptions(ctx, args, stderr)
	if err != nil {
		return err
	}
	var result any
	if opts.Manifest != "" {
		report, err := reportResearchTimeline(ctx, opts.Manifest, opts.AsOf, opts.Config)
		if err != nil {
			return err
		}
		result = report
	} else {
		f, err := market.LoadResearchFeed(opts.Path, opts.Pin, opts.AsOf)
		if err != nil {
			return err
		}
		var report researchReport
		if opts.ReportCacheDir == "" {
			report, err = reportResearch(ctx, f, opts.AsOf, opts.Config)
		} else {
			cache, e := research.OpenReportCache(opts.ReportCacheDir)
			if e != nil {
				return e
			}
			build, e := research.BuildDigest()
			if e != nil {
				return e
			}
			report, err = cachedResearchReport(ctx, f, opts.AsOf, opts.Config, cache, build, reportResearch)
		}
		if err != nil {
			return err
		}
		result = report
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if len(raw) >= maxResearchReportBytes {
		return market.ErrResearchUnavailable
	}
	raw = append(raw, '\n')
	if err = ctx.Err(); err != nil {
		return err
	}
	n, err := out.Write(raw)
	if err == nil && n != len(raw) {
		return io.ErrShortWrite
	}
	return err
}
