package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func analysisCard(k palette, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(11, 12, 11, 12), s.Gap(8), s.Radius(8), s.Background(k.field), s.BorderWidth(1), s.BorderColor(k.line)).Children(body)
}

func analysisBadge(text string, fg, bg s.Color) {
	ui.Row().Style(s.Padding(2, 7), s.Radius(4), s.Background(bg), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(fg), s.SingleLine(true))
	})
}

func (a *application) refreshAnalysisUI() {
	if a.analysisRevision != nil {
		a.analysisRevision.Set(a.analysisRevision.Peek() + 1)
	}
	a.publishUI()
}

func (a *application) repaintAnalysisResult(owner *cell) {
	if a.chartContext != nil && owner.chartEl.Valid() {
		a.chartContext.Post(func() {
			owner.repaintData()
			a.refreshAnalysisUI()
		})
	}
}

type analysisViewRevision struct {
	gen            int
	analysis, data uint64
}

// Keep the pressed button mounted while live results update. A chart change
// still replaces the old controls immediately.
func (a *application) liveAnalysisBody(cl *cell, build func(onPress func(bool))) {
	ctx := ui.Current()
	held := ui.NewSignal(false)
	var shown analysisViewRevision
	var cancelRelease func()
	ui.OnCleanup(func() {
		if cancelRelease != nil {
			cancelRelease()
		}
	})
	onPress := func(down bool) {
		if cancelRelease != nil {
			cancelRelease()
			cancelRelease = nil
		}
		if down {
			held.Set(true)
			return
		}
		// Let MyGo deliver the click (or cancel) before rebuilding its target.
		cancelRelease = ctx.After(0, func() {
			cancelRelease = nil
			held.Set(false)
		})
	}
	ui.DynamicOn(func() analysisViewRevision {
		next := analysisViewRevision{gen: cl.gen, analysis: a.analysisRevision.Get()}
		if cl.dataRevision != nil {
			next.data = cl.dataRevision.Get()
		}
		if held.Get() && next.gen == shown.gen {
			return shown
		}
		return next
	}, func(next analysisViewRevision) {
		changedChart := next.gen != shown.gen
		shown = next
		if changedChart {
			held.Set(false)
		}
		build(onPress)
	})
}
