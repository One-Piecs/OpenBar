package main

import (
	"fmt"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) hiddenPaneLegend(t *ui.Theme, k palette, ind *indicator) {
	kind, ok := kindOf(ind.Kind)
	if !ok || !kind.pane || !ind.Hidden || ind.hiddenOnInterval(a.currentInterval()) {
		return
	}
	id := ind.ID
	ui.Row().Key(fmt.Sprintf("hidden-pane-%d", id)).Style(mygostyle.Height(22), mygostyle.MaxWidth(mygostyle.Fill), mygostyle.AlignSelf(mygostyle.Start), mygostyle.Padding(0, 6, 0, 2), mygostyle.Align(mygostyle.Center), mygostyle.Gap(4), mygostyle.Radius(4), mygostyle.Background(a.set.Chart.Background.or(k.bg).Alpha(0.85)), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line)).Children(func() {
		legendButton(t, k, fmt.Sprintf("hidden-pane-show-%d", id), "显示指标", eyeOffIcon).OnClick(func() {
			if current := a.indicatorByID(id); current != nil {
				current.Hidden = false
				a.save()
			}
		})
		ui.Text(kindDisplayName(kind)).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Shrink(1))
	})
}

// Restore the most recently added hidden instance without changing its settings.
func (a *application) restoreHiddenPaneIndicator(kind string) {
	for i := len(a.indicators) - 1; i >= 0; i-- {
		if a.indicators[i].Kind == kind && a.indicators[i].Hidden {
			a.indicators[i].Hidden = false
			a.save()
			return
		}
	}
}
