package main

import (
	"candle/lang"

	"github.com/egoist/mygo/ui"
)

const (
	analysisDockMinH = 120
	analysisDockDefaultH = 240
	analysisDockMaxH = 640
)

func (a *application) chanRightDock() bool { return a.set.ChanPricePane && !a.set.ChanPriceBottom }
func (a *application) waveRightDock() bool { return a.set.WavePane && !a.set.WavePaneBottom }
func (a *application) chanBottomDock() bool { return a.set.ChanPricePane && a.set.ChanPriceBottom }
func (a *application) waveBottomDock() bool { return a.set.WavePane && a.set.WavePaneBottom }

func (a *application) analysisBottomCount() int {
	n := 0
	if a.chanBottomDock() { n++ }
	if a.waveBottomDock() { n++ }
	return n
}

// Reserve a minimum for each analysis dock before applying the existing
// watch-band limit. No preference is changed by temporary window constraints.
func (a *application) watchBandMaxHeight(wh float32) float32 {
	n:=a.analysisBottomCount()
	if n==0{return max(wh-topChrome-chartMinH,watchMinH)}
	return max(wh-topChrome-bottomBarH-chartMinH-float32(n*analysisDockMinH),watchMinH)
}

func (a *application) analysisDockBudget() float32 {
	if a.winH <= 0 { return analysisDockMaxH*2 }
	room := a.winH-topChrome-bottomBarH-chartMinH
	if a.set.Chart.Watchlist == "bottom" {
		if a.set.Chart.WatchFolded { room -= watchFoldW } else {
			room -= min(float32(a.set.Chart.WatchH), a.watchBandMaxHeight(a.winH))
		}
	}
	return max(0, room)
}

func (a *application) analysisDockHeights() (chanH, waveH float32) {
	n := a.analysisBottomCount()
	if n == 0 { return }
	room := a.analysisDockBudget()
	floor := min(float32(analysisDockMinH), room/float32(n))
	preferred := func(v float64) float32 {
		if v <= 0 { v = analysisDockDefaultH }
		return min(max(float32(v), floor), analysisDockMaxH)
	}
	if a.chanBottomDock() {
		limit := room
		if a.waveBottomDock() { limit -= floor }
		chanH = min(preferred(a.set.ChanPriceH), limit)
	}
	if a.waveBottomDock() {
		waveH = min(preferred(a.set.WavePaneH), room-chanH)
	}
	return
}

func (a *application) analysisDockHeight(which string) float32 {
	ch, w := a.analysisDockHeights()
	if which == "chan" { return ch }
	return w
}

// Reuse the same panel instance and content, in exactly one layout slot.
func (a *application) analysisBottomDocks(c *ui.Context, t *ui.Theme, k palette) {
	if a.chanBottomDock() { a.chanPricePanel(c,t,k) }
	if a.waveBottomDock() { a.waveDockPanel(c,t,k) }
}

func (a *application) analysisDockPositionButton(c *ui.Context,t *ui.Theme,k palette,which string,bottom bool) {
	label, icon := "停靠底部", watchBottomIcon
	if bottom { label, icon = "停靠右侧", watchRightIcon }
	title := "缠论价位面板"
	if which == "wave" { title = "波浪面板" }
	tip := lang.T(title) + " · " + lang.T(label)
	b := ui.ButtonBase(c.Key(which+"-dock-position")).Size(24,24).Shrink(0).Center().Radius(4).Cursor(ui.CursorPointer).Label(tip).Tooltip(tip)
	if b.Hovered() { b.Background(k.hover) }
	b.Children(func(){ ui.Icon(c,icon).Size(15,15).TextColor(t.TextMuted) })
	if b.Clicked() {
		// Defer the layout mutation so a move cannot render twice in one frame.
		a.later = append(a.later,func(){
			if which == "chan" { a.set.ChanPriceBottom = !bottom } else { a.set.WavePaneBottom = !bottom }
			a.save()
		})
		c.Invalidate()
	}
}

func (a *application) analysisDockSplitter(c *ui.Context,k palette,which string) {
	label := "拖动调整缠论价位面板的高度"
	if which == "wave" { label = "拖动调整波浪面板的高度" }
	grip := ui.Box(c.Key(which+"-bottom-splitter")).Absolute().Top(0).Left(0).Right(0).Height(5).Cursor(ui.CursorResizeRow).Label(lang.T(label))
	if grip.Hovered() || grip.Dragging() {
		grip.Children(func(){ ui.Box(c).FillWidth().Height(3).Background(k.accent.Alpha(0.6)) })
	}
	if _,dy,ok:=grip.Dragged();ok && dy!=0 {
		ch,w := a.analysisDockHeights()
		h,other := ch,w
		preferred := &a.set.ChanPriceH
		if which=="wave" { h,other=w,ch; preferred=&a.set.WavePaneH }
		limit := min(float32(analysisDockMaxH),max(float32(0),a.analysisDockBudget()-other))
		if limit<=0{return} // never overwrite a saved height with a temporary zero budget
		floor := min(float32(analysisDockMinH),limit)
		*preferred=float64(min(max(h-dy,floor),limit))
		c.Invalidate()
	}
	if _,_,ended:=grip.DragEnded();ended { a.save() }
}
