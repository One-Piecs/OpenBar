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
