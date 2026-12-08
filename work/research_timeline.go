package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"candle/market"
)

const maxResearchManifest = 64 << 10
const maxResearchTimeline = 16
const maxResearchReportBytes = 16 << 20

type researchTimelineStep struct {
	Path string                 `json:"path"`
	Pin  market.ResearchFeedPin `json:"pin"`
}
type researchTimelineManifest struct {
	Version int                    `json:"version"`
	Steps   []researchTimelineStep `json:"steps"`
}
type researchTimelineEntry struct {
	Replacement string         `json:"replacement"`
	Report      researchReport `json:"report"`
}
type researchTimelineReport struct {
	Version int                     `json:"version"`
	Mode    string                  `json:"mode"`
	Entries []researchTimelineEntry `json:"entries"`
}

func readResearchManifest(path string) (researchTimelineManifest, error) {
	var m researchTimelineManifest
	st, err := os.Stat(path)
	if err != nil {
		return m, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchManifest {
		return m, market.ErrResearchUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	st, err = f.Stat()
	if err != nil {
		return m, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchManifest {
		return m, market.ErrResearchUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxResearchManifest+1))
	if err != nil {
		return m, err
	}
	if len(raw) > maxResearchManifest {
		return m, market.ErrResearchUnavailable
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&m) != nil || dec.Decode(new(any)) != io.EOF || m.Version != 1 || len(m.Steps) < 1 || len(m.Steps) > maxResearchTimeline {
		return researchTimelineManifest{}, market.ErrResearchUnavailable
	}
	for i := range m.Steps {
		s := &m.Steps[i]
		if s.Path == "" {
			return researchTimelineManifest{}, market.ErrResearchUnavailable
		}
		if !filepath.IsAbs(s.Path) {
			s.Path = filepath.Join(filepath.Dir(path), s.Path)
		}
	}
	return m, nil
}

// reportResearchTimeline reconstructs each explicitly pinned archive in
// registration order. It never mixes versions or synthesizes intermediate
// history; an invalid step discards the entire report.
func reportResearchTimeline(ctx context.Context, manifestPath string, asOf time.Time, cfg researchStructureConfig) (researchTimelineReport, error) {
	if err := ctx.Err(); err != nil {
		return researchTimelineReport{}, err
	}
	m, err := readResearchManifest(manifestPath)
	if err != nil {
		return researchTimelineReport{}, err
	}
	out := researchTimelineReport{Version: 1, Mode: "archived_replacements_only", Entries: make([]researchTimelineEntry, 0, len(m.Steps))}
	var previous market.ResearchIdentity
	for i, s := range m.Steps {
		if err = ctx.Err(); err != nil {
			return researchTimelineReport{}, err
		}
		feed, err := market.LoadResearchFeed(s.Path, s.Pin, asOf)
		if err != nil {
			return researchTimelineReport{}, err
		}
		frame, err := feed.Frame(asOf)
		if err != nil {
			return researchTimelineReport{}, err
		}
		reason := "initial"
		if i > 0 {
			reason, err = market.ResearchTransition(previous, frame.Identity)
			if err != nil {
				return researchTimelineReport{}, err
			}
		}
		// Each analysis is independently evaluated at its archive availability.
		report, err := reportResearch(ctx, feed, time.UnixMilli(frame.Identity.SavedAt), cfg)
		if err != nil {
			return researchTimelineReport{}, err
		}
		if report.Identity != frame.Identity {
			return researchTimelineReport{}, market.ErrResearchUnavailable
		}
		out.Entries = append(out.Entries, researchTimelineEntry{reason, report})
		previous = frame.Identity
	}
	return out, nil
}
