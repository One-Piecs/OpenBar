package main

import (
	"candle/lang"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	analysisDockMinH     = 120
	analysisDockDefaultH = 240
	analysisDockMaxH     = 640
)

func (a *application) chanRightDock() bool {
	return a.set.ChanPricePane && !a.set.ChanPriceWindow && !a.set.ChanPriceBottom
}
func (a *application) waveRightDock() bool {
	return a.set.WavePane && !a.set.WavePaneWindow && !a.set.WavePaneBottom
}
func (a *application) chanBottomDock() bool {
	return a.set.ChanPricePane && !a.set.ChanPriceWindow && a.set.ChanPriceBottom
}
func (a *application) waveBottomDock() bool {
	return a.set.WavePane && !a.set.WavePaneWindow && a.set.WavePaneBottom
}

func (a *application) analysisBottomCount() int {
	n := 0
	if a.chanBottomDock() {
		n++
	}
	if a.waveBottomDock() {
		n++
	}
	return n
}

// Reserve a minimum for each analysis dock before applying the existing
// watch-band limit. No preference is changed by temporary window constraints.
func (a *application) watchBandMaxHeight(wh float32) float32 {
	n := a.analysisBottomCount()
	if n == 0 {
		return max(wh-topChrome-chartMinH, watchMinH)
	}
	return max(wh-topChrome-bottomBarH-chartMinH-float32(n*analysisDockMinH), watchMinH)
}

func (a *application) analysisDockBudget() float32 {
	if a.winH <= 0 {
		return analysisDockMaxH * 2
	}
	room := a.winH - topChrome - bottomBarH - chartMinH
	if a.set.Chart.Watchlist == "bottom" {
		if a.set.Chart.WatchFolded {
			room -= watchFoldW
		} else {
			room -= min(float32(a.set.Chart.WatchH), a.watchBandMaxHeight(a.winH))
		}
	}
	return max(0, room)
}

func (a *application) analysisDockHeights() (chanH, waveH float32) {
	n := a.analysisBottomCount()
	if n == 0 {
		return
	}
	room := a.analysisDockBudget()
	floor := min(float32(analysisDockMinH), room/float32(n))
	preferred := func(v float64) float32 {
		if v <= 0 {
			v = analysisDockDefaultH
		}
		return min(max(float32(v), floor), analysisDockMaxH)
	}
	if a.chanBottomDock() {
		limit := room
		if a.waveBottomDock() {
			limit -= floor
		}
		chanH = min(preferred(a.set.ChanPriceH), limit)
	}
	if a.waveBottomDock() {
		waveH = min(preferred(a.set.WavePaneH), room-chanH)
	}
	return
}

func (a *application) analysisDockHeight(which string) float32 {
	ch, w := a.analysisDockHeights()
	if which == "chan" {
		return ch
	}
	return w
}

func (a *application) analysisDockPositionButton(t *ui.Theme, k palette, which string, bottom bool) {
	label, icon := "停靠底部", watchBottomIcon
	if bottom {
		label, icon = "停靠右侧", watchRightIcon
	}
	title := "缠论价位面板"
	if which == "wave" {
		title = "波浪面板"
	}
	tip := lang.T(title) + " · " + lang.T(label)
	b := ui.ButtonBase().Key(which+"-dock-position").Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4), s.Cursor(s.CursorPointer)).Label(tip).Tooltip(tip)
	b.Style(s.Hover(s.Background(k.hover)))
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(t.TextMuted))
	})
	b.OnClick(func() {
		if which == "chan" {
			a.set.ChanPriceBottom = !bottom
		} else {
			a.set.WavePaneBottom = !bottom
		}
		a.save()
	})
}

func (a *application) analysisDockSplitter(k palette, which string) {
	label := "拖动调整缠论价位面板的高度"
	if which == "wave" {
		label = "拖动调整波浪面板的高度"
	}
	grip := ui.Box().Key(which+"-bottom-splitter").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(5), s.Cursor(s.CursorResizeRow)).Label(lang.T(label))
	grip.Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Hovered() || p.Pressed() {
			r.H = 3
			p.Fill(r, k.accent.Alpha(0.6), 0)
		}
	})
	onHandleDrag(grip, func(_, dy float32) {
		ch, w := a.analysisDockHeights()
		h, other := ch, w
		preferred := &a.set.ChanPriceH
		if which == "wave" {
			h, other = w, ch
			preferred = &a.set.WavePaneH
		}
		limit := min(float32(analysisDockMaxH), max(float32(0), a.analysisDockBudget()-other))
		if limit <= 0 {
			return
		} // never overwrite a saved height with a temporary zero budget
		floor := min(float32(analysisDockMinH), limit)
		*preferred = float64(min(max(h-dy, floor), limit))
		a.publishUI()
	}, a.save, nil)
}

func analysisSideSplitter(k palette, key, label string) ui.Element {
	grip := ui.Box().Key(key).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(5), s.Cursor(s.CursorResizeColumn)).Label(lang.T(label))
	grip.Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Hovered() || p.Pressed() {
			r.W = 3
			p.Fill(r, k.accent.Alpha(0.6), 0)
		}
	})
	return grip
}
