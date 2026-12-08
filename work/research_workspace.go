package main

import (
	"context"
	"fmt"
	"time"

	"candle/lang"
	"candle/market"

	"github.com/egoist/mygo/ui"
)

const researchBarsPerPage = 48

// researchWorkspace owns only a verified immutable frame and its retrospective
// geometry. It deliberately has no application, live Feed, or signal state.
type researchWorkspace struct {
	audit *market.ResearchAuditDecision
	frame        market.ResearchFrame
	report       researchReport
	index        map[int64]int
	page         int
	chanVisible  bool
	waveVisible  bool
	lo, hi       float64
}

func newResearchWorkspace(ctx context.Context, opts researchOptions) (*researchWorkspace, error) {
	if opts.Path == "" || opts.Manifest != "" {
		return nil, market.ErrResearchUnavailable
	}
	feed, err := market.LoadResearchFeed(opts.Path, opts.Pin, opts.AsOf)
	if err != nil {
		return nil, err
	}
	return researchWorkspaceForFeed(ctx, feed, opts.AsOf, opts.Config)
}

func researchWorkspaceForFeed(ctx context.Context, feed *market.ResearchFeed, asOf time.Time, cfg researchStructureConfig) (*researchWorkspace, error) {
	report, err := reportResearch(ctx, feed, asOf, cfg)
	if err != nil {
		return nil, err
	}
	frame, err := feed.Frame(asOf)
	if err != nil || frame.Identity != report.Identity {
		return nil, market.ErrResearchUnavailable
	}
	w := &researchWorkspace{frame: frame, report: report, index: make(map[int64]int, len(frame.Bars)), chanVisible: true, waveVisible: true}
	for i, b := range frame.Bars {
		w.index[b.T] = i
		if i == 0 {
			w.lo, w.hi = b.L, b.H
		} else {
			w.lo, w.hi = min(w.lo, b.L), max(w.hi, b.H)
		}
	}
	if w.lo == w.hi && w.lo > 0 {
		w.lo, w.hi = w.lo*0.99, w.hi*1.01
	}
	return w, nil
}

func (w *researchWorkspace) pages() int {
	return max(1, (len(w.frame.Bars)+researchBarsPerPage-1)/researchBarsPerPage)
}

func (w *researchWorkspace) pageRange() (int, int) {
	start := w.page * researchBarsPerPage
	return start, min(start+researchBarsPerPage, len(w.frame.Bars))
}

func (w *researchWorkspace) movePage(delta int) {
	w.page = min(max(0, w.page+delta), w.pages()-1)
}

func (w *researchWorkspace) render(c *ui.Context) {
	t := c.Theme()
	id := w.frame.Identity
	start, end := w.pageRange()
	ui.Column(c).FillWidth().FillHeight().Padding(12).Gap(8).Children(func() {
		ui.Text(c, lang.T("离线研究工作区")).FontSize(20).FontWeight(700)
		ui.Text(c, lang.T("仅回顾性结构预览 · 覆盖及最终性未知 · 不用于实时信号")).TextColor(t.TextMuted).FontSize(13)
		ui.Text(c, fmt.Sprintf("%s · 1m · %s · %s", id.Pin.Symbol, lang.T("前复权"), lang.T("常规交易时段"))).FontSize(15).FontWeight(600)
		ui.Text(c, lang.F("归档时间（UTC）：%s", time.UnixMilli(id.SavedAt).UTC().Format(time.RFC3339))).FontSize(12)
		ui.Text(c, "Basis: "+id.Pin.Basis).FontSize(11).SingleLine()
		ui.Text(c, "Snapshot: "+id.Pin.SnapshotID).FontSize(11).SingleLine()
		ui.Text(c, "Scope: "+id.Pin.Scope+" · Input: "+id.InputID).FontSize(11).SingleLine()
		if w.audit != nil {
			ui.Text(c, lang.F("审计计划 %s / %s · 已完整重算", w.audit.Action, w.audit.Reason)).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("research-chan"), lang.T("切换缠论结构")).Clicked() {
				w.chanVisible = !w.chanVisible
				c.Invalidate()
			}
			if ui.Button(c.Key("research-wave"), lang.T("切换波浪转折点")).Clicked() {
				w.waveVisible = !w.waveVisible
				c.Invalidate()
			}
			ui.Text(c, lang.F("分型 %d · 笔 %d · 线段 %d · Wave %d", len(w.report.Pivots), len(w.report.Pens), len(w.report.Segments), len(w.report.Wave))).FontSize(12)
		})
		ui.Text(c, lang.T("蓝色：笔及笔中枢；橙色：线段及线段中枢；紫色：波浪转折点")).FontSize(12).TextColor(t.TextMuted)
		if w.report.WaveStatus == "missing_close_boundary" {
			ui.Text(c, lang.T("波浪不可用：缺少可靠收盘边界")).FontSize(12).TextColor(t.TextMuted)
		} else if w.report.WaveStatus == "insufficient" {
			ui.Text(c, lang.T("波浪转折点不足")).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Text(c, researchFusionLabel(w.report)).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c.Key("research-plot")).FillWidth().Grow(1).MinHeight(0).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
			w.draw(p, r, paletteFor(t.Dark), start, end)
		})
		if start < end {
			ui.Text(c, fmt.Sprintf("%s — %s UTC  |  %.8g – %.8g", time.UnixMilli(w.frame.Bars[start].T).UTC().Format("2006-01-02 15:04"), time.UnixMilli(w.frame.Bars[end-1].T).UTC().Format("2006-01-02 15:04"), w.lo, w.hi)).FontSize(12)
		} else {
			ui.Text(c, lang.T("快照无可显示行情")).FontSize(13)
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			if w.page > 0 && ui.Button(c.Key("research-prev"), lang.T("研究上一页")).Clicked() {
				w.movePage(-1)
				c.Invalidate()
			}
			ui.Text(c, fmt.Sprintf("%d / %d", w.page+1, w.pages())).FontSize(13)
			if w.page+1 < w.pages() && ui.Button(c.Key("research-next"), lang.T("研究下一页")).Clicked() {
				w.movePage(1)
				c.Invalidate()
			}
			ui.Text(c, lang.T("分页仅改变显示范围；横轴按已有K线排列，缺口不补造。")).FontSize(12).TextColor(t.TextMuted)
		})
	})
}

// Shared drawing inputs carry no archive or V3 provenance.
type researchPlotLayers struct {
	Pivots []researchReportPivot
	Pens, Segments []researchReportLeg
	PenZones, SegmentZones []researchReportZone
	Wave []researchWavePoint
}

func (w *researchWorkspace) draw(p *ui.Painter,r ui.Rect,k palette,start,end int){
	v:=w.report
	drawResearchPlot(p,r,k,start,end,w.frame.Bars,w.index,w.lo,w.hi,w.chanVisible,w.waveVisible,researchPlotLayers{v.Pivots,v.Pens,v.Segments,v.PenZones,v.SegmentZones,v.Wave})
}

func drawResearchPlot(p *ui.Painter, r ui.Rect, k palette, start, end int, bars []market.Bar, index map[int64]int, lo,hi float64, chanVisible,waveVisible bool, layers researchPlotLayers) {
	p.Fill(r, k.bg, 0)
	if start >= end || r.W <= 16 || r.H <= 16 || hi <= lo {
		return
	}
	plot := ui.Rect{X: r.X + 8, Y: r.Y + 8, W: r.W - 16, H: r.H - 16}
	step := plot.W / float32(end-start)
	x := func(i int) float32 { return plot.X + (float32(i-start)+0.5)*step }
	y := func(price float64) float32 { return plot.Y + float32((hi-price)/(hi-lo))*plot.H }
	pen, segment, wave := ui.Hex("#4285df"), ui.Hex("#e49d27"), ui.Hex("#9b79d0")
	p.Clip(plot, 0, func() {
		for i := 0; i <= 4; i++ {
			yy := plot.Y + float32(i)*plot.H/4
			p.Line(plot.X, yy, plot.X+plot.W, yy, 1, k.line)
		}
		zones := func(items []researchReportZone, col ui.Color) {
			for _, z := range items {
				a, aOK := index[z.Start]
				b, bOK := index[z.End]
				if !aOK || !bOK || a >= end || b < start {
					continue
				}
				p.Fill(ui.Rect{X: x(a), Y: y(z.High), W: x(b) - x(a), H: y(z.Low) - y(z.High)}, col.Alpha(0.16), 0)
			}
		}
		if chanVisible {
			zones(layers.PenZones, pen)
			zones(layers.SegmentZones, segment)
		}
		for i := start; i < end; i++ {
			b := bars[i]
			col := k.up
			if b.C < b.O {
				col = k.down
			}
			xc := x(i)
			p.Line(xc, y(b.H), xc, y(b.L), 1, col)
			top, bottom := y(max(b.O, b.C)), y(min(b.O, b.C))
			bw := max(1, min(14, step*0.65))
			p.Fill(ui.Rect{X: xc - bw/2, Y: top, W: bw, H: max(1, bottom-top)}, col, 0)
		}
		legs := func(items []researchReportLeg, col ui.Color, width float32) {
			for _, l := range items {
				a, aOK := index[l.From.OpenAt]
				b, bOK := index[l.To.OpenAt]
				if aOK && bOK && max(a, b) >= start && min(a, b) < end {
					p.Line(x(a), y(l.From.Price), x(b), y(l.To.Price), width, col)
				}
			}
		}
		if chanVisible {
			legs(layers.Pens, pen, 1.2)
			legs(layers.Segments, segment, 2)
			for _, pt := range layers.Pivots {
				if i, ok := index[pt.Point.OpenAt]; ok && i >= start && i < end {
					var path ui.Path
					p.FillPath(path.Circle(x(i), y(pt.Point.Price), 2), pen)
				}
			}
		}
		if waveVisible {
			for _, pt := range layers.Wave {
				if i, ok := index[pt.OpenAt]; ok && i >= start && i < end {
					var path ui.Path
					p.FillPath(path.Circle(x(i), y(pt.Price), 3), wave)
				}
			}
		}
	})
}

func researchFusionLabel(r researchReport) string {
	label := "几何方向不可比较"
	switch r.Fusion.Relation {
	case "aligned":
		label = "几何方向相同"
	case "opposed":
		label = "几何方向相反"
	case "flat":
		label = "至少一段几何方向持平"
	}
	pine := "Pine 归档诊断不可用"
	if r.PineArchive != nil {
		pine = "Pine 归档诊断一致"
	}
	return lang.F("Fusion（非信号）：%s · %s", lang.T(label), lang.T(pine))
}
