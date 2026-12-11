package main

import (
	"slices"

	"candle/lang"
	"candle/wave"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type waveWorkspacePage uint8

const (
	waveWorkspaceOverview waveWorkspacePage = iota
	waveWorkspaceStructure
	waveWorkspaceScenario
	waveWorkspaceTracking
)

func (p waveWorkspacePage) normalized() waveWorkspacePage {
	if p > waveWorkspaceTracking {
		return waveWorkspaceOverview
	}
	return p
}
func (p waveWorkspacePage) key() string {
	return [...]string{"overview", "structure", "scenario", "tracking"}[p.normalized()]
}
func (a *application) watchWaveWorkspaceTabs(t *ui.Theme, k palette) {
	analysisWorkspaceTabs(t, k, "wave", int(a.waveWorkspacePage.normalized()), []string{"overview", "structure", "scenario", "tracking"}, []string{"总览", "结构", "推演", "跟踪"}, func(next int) { a.waveWorkspacePage = waveWorkspacePage(next); a.refreshAnalysisUI() })
}

// Stable standard navigation, plus only existing explicitly enabled extensions.
func waveWorkspaceDegrees(res wave.AnalysisResult) []wave.Degree {
	order := slices.Clone(wave.StandardDegrees)
	for _, d := range res.Order {
		if !slices.Contains(order, d) && slices.Contains(wave.IntradayExtensionDegrees, d) {
			order = append(order, d)
		}
	}
	return order
}
func waveWorkspaceDegreeAvailable(res wave.AnalysisResult, d wave.Degree) bool {
	row := res.Levels[d]
	return row != nil && !row.Skipped && len(row.Bars) > 0
}

func (a *application) watchWaveWorkspaceDegrees(t *ui.Theme, k palette, res wave.AnalysisResult) {
	selected := a.selectedWaveDegree(res)
	ui.Text(lang.T("当前分析级别")).Style(s.FontSize(10.5), s.TextColor(t.TextMuted))
	ui.Text(lang.T("仅可选择已有有效数据的级别")).Style(s.FontSize(10), s.TextColor(t.TextMuted))
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(4), s.GapY(4), s.Width(s.Fill)).Children(func() {
		for _, deg := range waveWorkspaceDegrees(res) {
			available := waveWorkspaceDegreeAvailable(res, deg)
			b := ui.ButtonBase().Key("wave-quick-degree-"+string(deg)).Style(s.Height(24), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1), s.BorderColor(k.line)).Label(string(deg))
			fg := t.TextMuted
			if available {
				b.Style(s.Cursor(s.CursorPointer))
				if deg == selected {
					b.Style(s.Background(k.field), s.BorderWidth(1), s.BorderColor(k.accent))
					fg = k.text
				} else {
					b.Style(s.Hover(s.Background(k.hover)))
				}
			} else {
				b.Tooltip(lang.T("该级别数据暂不可用"))
			}
			b.Children(func() {
				ui.Text(string(deg)).Style(s.FontSize(11), s.TextColor(fg), s.SingleLine(true))
			})
			b.Disabled(!available).OnClick(func() {
				a.waveDegree = deg
				a.refreshAnalysisUI()
			})
		}
	})
}
