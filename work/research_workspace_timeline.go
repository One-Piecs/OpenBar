package main

import (
	"context"
	"time"

	"candle/lang"
	"candle/market"

	"github.com/egoist/mygo/ui"
)

type researchWorkspaceEntry struct {
	view        *researchWorkspace
	replacement string
}

// The timeline stores independent analyzed frames. It does not keep the
// source bundles, share chart state, or reload files when a step is selected.
type researchWorkspaceTimeline struct {
	entries []researchWorkspaceEntry
	active  int
}

func newResearchWorkspaceTimeline(ctx context.Context, opts researchOptions) (*researchWorkspaceTimeline, error) {
	if opts.ReportCacheDir != "" {
		return nil, market.ErrResearchUnavailable
	}
	out := &researchWorkspaceTimeline{}
	if opts.Manifest == "" {
		view, err := newResearchWorkspace(ctx, opts)
		if err != nil {
			return nil, err
		}
		out.entries = append(out.entries, researchWorkspaceEntry{view, "initial"})
		return out, nil
	}
	if opts.Path != "" || opts.Pin != (market.ResearchFeedPin{}) {
		return nil, market.ErrResearchUnavailable
	}
	err := walkResearchTimeline(ctx, opts.Manifest, opts.AsOf, func(feed *market.ResearchFeed, id market.ResearchIdentity, reason string, audit *market.ResearchAuditDecision) error {
		view, err := researchWorkspaceForFeed(ctx, feed, time.UnixMilli(id.SavedAt), opts.Config)
		if err != nil {
			return err
		}
		if view.frame.Identity != id {
			return market.ErrResearchUnavailable
		}
		view.audit = audit
		out.entries = append(out.entries, researchWorkspaceEntry{view, reason})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (w *researchWorkspaceTimeline) render(c *ui.Context) {
	if len(w.entries) == 1 {
		w.entries[0].view.render(c)
		return
	}
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		ui.Row(c).FillWidth().Padding(8).Gap(8).AlignItems(ui.Center).Children(func() {
			if w.active > 0 && ui.Button(c.Key("archive-prev"), lang.T("上一个归档")).Clicked() {
				w.active--
				c.Invalidate()
			}
			ui.Text(c, lang.F("归档 %d / %d", w.active+1, len(w.entries))).FontSize(14).FontWeight(600)
			if w.active+1 < len(w.entries) && ui.Button(c.Key("archive-next"), lang.T("下一个归档")).Clicked() {
				w.active++
				c.Invalidate()
			}
			label := "初始归档"
			switch w.entries[w.active].replacement {
			case "basis_replacement":
				label = "复权版本替换 · 已完整重算"
			case "archive_replacement":
				label = "归档替换 · 已完整重算"
			}
			ui.Text(c, lang.T(label)).FontSize(12)
		})
		ui.Box(c.Key("archive-content")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
			w.entries[w.active].view.render(c)
		})
	})
}

