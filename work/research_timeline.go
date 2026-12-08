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
	AuditPath string `json:"audit_path,omitempty"`
	AuditSHA256 string `json:"audit_sha256,omitempty"`
}
type researchTimelineEntry struct {
	Replacement string         `json:"replacement"`
	Report      researchReport `json:"report"`
	Audit *market.ResearchAuditDecision `json:"audit,omitempty"`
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
	if dec.Decode(&m) != nil || dec.Decode(new(any)) != io.EOF || (m.Version != 1 && m.Version != 2) || len(m.Steps) < 1 || len(m.Steps) > maxResearchTimeline {
		return researchTimelineManifest{}, market.ErrResearchUnavailable
	}
	if (m.Version == 1 && (m.AuditPath != "" || m.AuditSHA256 != "")) || (m.Version == 2 && (m.AuditPath == "" || m.AuditSHA256 == "")) {
		return researchTimelineManifest{}, market.ErrResearchUnavailable
	}
	if m.Version == 2 && !filepath.IsAbs(m.AuditPath) {
		m.AuditPath = filepath.Join(filepath.Dir(path), m.AuditPath)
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

// walkResearchTimeline validates archive availability and transition identity
// once for both the CLI and graphical consumers. Callers build their results
// privately and publish only after the entire traversal succeeds.
func walkResearchTimeline(ctx context.Context, manifestPath string, asOf time.Time, visit func(*market.ResearchFeed, market.ResearchIdentity, string, *market.ResearchAuditDecision) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m, err := readResearchManifest(manifestPath)
	if err != nil {
		return err
	}
	var audit *market.ResearchAudit
	if m.Version == 2 {
		audit, err = market.LoadResearchAudit(m.AuditPath, m.AuditSHA256, len(m.Steps))
		if err != nil {
			return err
		}
	}
	var previous market.ResearchIdentity
	for i, s := range m.Steps {
		if err = ctx.Err(); err != nil {
			return err
		}
		feed, err := market.LoadResearchFeed(s.Path, s.Pin, asOf)
		if err != nil {
			return err
		}
		frame, err := feed.Frame(asOf)
		if err != nil {
			return err
		}
		reason := "initial"
		if i > 0 {
			reason, err = market.ResearchTransition(previous, frame.Identity)
			if err != nil {
				return err
			}
		}
		var decision *market.ResearchAuditDecision
		if audit != nil {
			decision, err = audit.Match(i, feed)
			if err != nil {
				return err
			}
		}
		if err = visit(feed, frame.Identity, reason, decision); err != nil {
			return err
		}
		previous = frame.Identity
	}
	return ctx.Err()
}

// reportResearchTimeline reconstructs each explicitly pinned archive in
// registration order. An invalid step discards the entire report.
func reportResearchTimeline(ctx context.Context, manifestPath string, asOf time.Time, cfg researchStructureConfig) (researchTimelineReport, error) {
	out := researchTimelineReport{Version: 1, Mode: "archived_replacements_only", Entries: []researchTimelineEntry{}}
	err := walkResearchTimeline(ctx, manifestPath, asOf, func(feed *market.ResearchFeed, id market.ResearchIdentity, reason string, audit *market.ResearchAuditDecision) error {
		report, err := reportResearch(ctx, feed, time.UnixMilli(id.SavedAt), cfg)
		if err != nil {
			return err
		}
		if report.Identity != id {
			return market.ErrResearchUnavailable
		}
		if audit != nil {
			out.Version = 2
		}
		out.Entries = append(out.Entries, researchTimelineEntry{Replacement: reason, Report: report, Audit: audit})
		return nil
	})
	if err != nil {
		return researchTimelineReport{}, err
	}
	return out, nil
}
