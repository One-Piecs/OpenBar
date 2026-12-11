package main

import (
	"candle/lang"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared visual navigation only. It owns no indicator, settings or engine state.
func analysisWorkspaceTabs(t *ui.Theme, k palette, prefix string, selected int, keys, labels []string, selectTab func(int)) {
	ui.Row().Key(prefix+"-workspace-tabs").Style(s.Width(s.Fill), s.NoShrink(true), s.Height(34), s.Padding(4, 8), s.Gap(3), s.Align(s.Center), s.BorderColor(k.line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		for i, key := range keys {
			label := lang.T(labels[i])
			b := ui.ButtonBase().Key(prefix+"-workspace-"+key).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(26), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(label)
			fg, weight := t.TextMuted, 500
			// Reserve the same border in every state to avoid hover jitter.
			b.Style(s.BorderWidth(1), s.BorderColor(s.Color{}))
			if selected == i {
				b.Style(s.Background(k.field), s.BorderColor(k.line))
				fg, weight = k.text, 600
			} else {
				b.Style(s.Hover(s.Background(k.hover)))
			}
			b.Children(func() {
				ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Weight(weight)), s.TextColor(fg), s.SingleLine(true))
			})
			b.OnClick(func() {
				selectTab(i)
			})
		}
	})
}
