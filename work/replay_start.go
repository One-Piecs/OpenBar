package main

import (
	"math/rand/v2"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// Where the replay starts, after TradingView's: at a bar clicked, a date
// typed, the first bar there is, or one at random. The way last picked is
// what 回放 and the replay bar's button do from then on.

const (
	replayDate   = "date"
	replayFirst  = "first"
	replayRandom = "random"
)

var loopIcon = svg("<path d='M3 8V6.5a2 2 0 0 1 2-2h8M11 2.5l2 2-2 2M13 8v1.5a2 2 0 0 1-2 2H3M5 13.5l-2-2 2-2'/>")

var diceIcon = svg("<rect x='2.5' y='2.5' width='11' height='11' rx='2'/><circle cx='5.6' cy='5.6' r='.9' fill='currentColor'/><circle cx='8' cy='8' r='.9' fill='currentColor'/><circle cx='10.4' cy='10.4' r='.9' fill='currentColor'/>")

// replayMode is a way to pick a replay's start, by its settings.ReplayMode,
// and what the replay's bar says of it.
type replayMode struct {
	key, name, button, tip string
	icon                   *ui.SVG
}

var replayModes = []replayMode{
	{"", "选择 K 线", "切到此处", "重新选一根K线开始回放", scissorIcon},
	{replayDate, "选择日期", "选择日期", "重新选起点开始回放", calendarIcon},
	{replayFirst, "最早可用日期", "最早可用日期", "重新选起点开始回放", flagLine},
	{replayRandom, "随机 K 线", "随机 K 线", "重新选起点开始回放", diceIcon},
}

// beginReplay starts the chart's replay the way mode says, or takes the one
// running to a new start, and keeps mode for the next. For a loop it has both
// ends picked, the first bar's end on the chart.
func (a *application) beginReplay(mode string, loop bool) {
	if len(a.live()) < 2 || a.replay.restoring() {
		return
	}
	if a.set.ReplayMode != mode {
		a.set.ReplayMode = mode
		a.save()
	}
	defer func() { a.cell.repaintData(); a.publishUI() }()
	r, bars := &a.replay, a.loaded()
	n := len(bars)
	loop = loop && n > 2
	switch mode {
	case replayDate:
		if !r.active { // the bar with the other ways stays if no date is given
			a.startPicking()
		}
		a.openDate(a.cell, loop)
	case replayFirst:
		a.startPicking()
		if loop {
			r.pickLoop, r.pickFrom = true, bars[0].T
			return
		}
		a.cutAt(0)
	case replayRandom:
		a.startPicking()
		if loop {
			i := rand.IntN(n - 2)
			a.loopBars(i, i+1+rand.IntN(n-2-i))
			return
		}
		a.cutAt(rand.IntN(n * 9 / 10)) // the last tenth left to play
	default:
		a.startPicking()
		r.pickLoop = loop
	}
}

// readGoto is the time s names in the chart's zone. For a replay on bars of
// a day or longer it is that day's end: a session opens within its date.
func (a *application) readGoto(s string) (int64, bool) {
	s = strings.Join(strings.Fields(s), " ")
	for _, l := range gotoLayouts {
		if t, err := time.ParseInLocation(l, s, a.set.Chart.loc()); err == nil {
			if a.gotoReplay != nil && a.intervalMs() >= dayMs {
				t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location()).Add(-time.Millisecond)
			}
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

// submitReplayDate starts the replay at the date typed.
func (a *application) submitReplayDate() {
	at, ok := a.readGoto(a.gotoText)
	if !ok {
		a.gotoErr = lang.T(gotoFormat)
		return
	}
	to := int64(0)
	if a.gotoLoop {
		if to, ok = a.readGoto(a.gotoEnd); !ok || to == at {
			a.gotoErr = lang.T(gotoFormat)
			if ok {
				a.gotoErr = lang.T("循环的起点和终点不能相同")
			}
			return
		}
		at, to = min(at, to), max(at, to)
	}
	a.gotoOpen, a.gotoErr = false, ""
	a.replayAtTime(at, to)
}

// replayAtTime starts the replay at the bar holding at, or takes the one
// running there, older bars asked for as they are needed. It loops from there
// to the bar holding to, before the newest, unless to is 0.
func (a *application) replayAtTime(at, to int64) {
	live := a.live()
	n := len(live)
	at = min(at, live[n-2].T)
	if to != 0 {
		at, to = min(at, live[n-3].T), min(to, live[n-1].T-1)
	}
	a.replayFrom(&replayPending{at: at + 1, step: a.interval})
	if r := &a.replay; r.active {
		r.loopFrom, r.loopTo = 0, to
		if to != 0 {
			r.loopFrom = at
		}
	}
	a.publishUI()
}

// pickBar takes bar i of those shown as picked: the replay starts there, or
// it is one end of a loop, which starts with the second, in either order.
func (a *application) pickBar(i int) {
	r := &a.replay
	switch {
	case !r.pickLoop:
		a.cutAt(i)
	case r.pickFrom == 0:
		r.pickFrom, r.pickAt = a.bars[i].T, 0
		a.cell.repaintData()
		a.publishUI()
	default:
		from := firstBarAt(a.bars, r.pickFrom)
		a.loopBars(min(from, i), max(from, i))
	}
}

// loopBars loops the replay from bar i of those loaded to bar j, two bars at
// least, short of the newest.
func (a *application) loopBars(i, j int) {
	bars := a.loaded()
	j = min(max(j, i+1), len(bars)-2)
	i = min(i, j-1)
	a.replayAtTime(bars[i].T, bars[j+1].T-1)
}

// loops is whether the replay loops or, picking, is to.
func (r *replayState) loops() bool {
	if r.picking {
		return r.pickLoop
	}
	return r.loopTo != 0
}

// loopEnds is whether the replay is at its loop's last bar.
func (r *replayState) loopEnds() bool {
	bars, i := r.full, r.cut
	if r.subbed() {
		bars, i = r.sub, r.subCut
	}
	return r.loopTo != 0 && i+1 < len(bars) && bars[i+1].T > r.loopTo
}

// loopBack takes the replay to its loop's start, the view staying. Stepping
// by smaller bars it goes on in those it has, from the start bar's first.
func (a *application) loopBack() {
	r, v, sc := &a.replay, a.view, a.scale
	r.pending = &replayPending{at: r.loopFrom + 1, step: a.interval}
	if r.subbed() {
		r.pending.bars, r.pending.step = r.sub, r.step
	}
	a.restoreReplay()
	a.view, a.scale = v, sc
}

// toggleReplayLoop has the replay loop, its ends picked the way last chosen,
// or go on past the loop's end again.
func (a *application) toggleReplayLoop() {
	r := &a.replay
	if !r.loops() {
		a.beginReplay(a.set.ReplayMode, true)
		return
	}
	r.pickLoop, r.pickFrom, r.pickAt = false, 0, 0
	if !r.picking {
		r.loopFrom, r.loopTo = 0, 0
	}
	a.cell.repaintData()
	a.publishUI()
}

// pickHint says what the next click, or tap, picks.
func (r *replayState) pickHint(tap bool) string {
	switch {
	case r.pickFrom != 0:
		return "再选一根 K 线作循环终点"
	case r.pickLoop:
		return "先选一根 K 线作循环起点"
	case tap:
		return "点一下 K 线选起点"
	}
	return "点击一根 K 线开始回放"
}

// pickAction is what the button taking the bar a finger marked does.
func (r *replayState) pickAction() string {
	if r.pickLoop && r.pickFrom == 0 {
		return "设为起点"
	}
	return "开始回放"
}

// drawLoop tints the replay's loop, marked A and B at its ends on the time
// axis, the bars to come too; while its end is being picked, A alone.
func (a *application) drawLoop(p *ui.Painter, plot ui.Rect, bottom float32, v view, k palette, size float32) {
	r := &a.replay
	bars, _ := a.displayBars()
	n := len(bars)
	from := r.loopFrom
	if r.picking {
		from = r.pickFrom
	}
	if from == 0 || n == 0 {
		return
	}
	mark := func(x float32, name string) {
		if x < plot.X || x > plot.X+plot.W {
			return
		}
		strokeLine(p, x, plot.Y, x, bottom, 1, k.accent, lineDashed)
		p.Fill(ui.Rect{X: x - 9, Y: bottom + 3, W: 18, H: timeH - 6}, k.accent, 2)
		label(p, x, bottom+timeH/2, span(name, size+0.5, onColor(k.accent), 0), alignCenter)
	}
	x0 := plot.X + v.x(firstBarAt(bars, from+1)-1, plot.W, n)
	if !r.picking {
		left := firstBarAt(r.full, r.loopTo+1) - 1 - r.cut // the loop's bars to come
		x1 := plot.X + v.x(n-1+left, plot.W, n)
		l, w := max(x0, plot.X), min(x1, plot.X+plot.W)
		if w > l {
			p.Fill(ui.Rect{X: l, Y: plot.Y, W: w - l, H: bottom - plot.Y}, k.accent.Alpha(0.06), 0)
		}
		mark(x1, "B")
	}
	mark(x0, "A")
}

// replayLoopButton switches the replay's loop.
func (a *application) replayLoopButton(t *ui.Theme, k palette) {
	owner := a.cell
	b := a.replayIconButton(t, k, "replay-loop", "区间循环", "区间循环：放到终点后回到起点重新放", loopIcon, len(a.loaded()) < 3, false)
	if a.replay.loops() {
		b.Style(mygostyle.Background(k.chosen))
	}
	b.OnClick(func() { a.on(owner, a.toggleReplayLoop) })
}

// replayModeButton opens the menu of the ways to pick the replay's start,
// alone, with no room for the loop's button beside it, the loop in it too.
func (a *application) replayModeButton(t *ui.Theme, k palette, icon *ui.SVG, alone bool) ui.Element {
	owner, r := a.cell, &a.replay
	b := ui.ButtonBase().Key("replay-mode").Style(mygostyle.Width(20), mygostyle.Height(30), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.Background(k.hover))).
		Label(lang.T("回放起点")).Tooltip(lang.T("回放起点"))
	b.Children(func() {
		i := ui.Icon(icon).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(t.Text))
		if !alone {
			i.Style(mygostyle.Width(10), mygostyle.Height(10), mygostyle.Rotate(-90))
		}
	})
	b.OnClick(func() { a.setPopup(&r.modeMenu, !r.modeMenu) })
	a.popover(b, a.popup(&r.modeMenu), func(panel ui.Element, m *menuKeys) {
		ui.Column().Style(mygostyle.Width(190), mygostyle.Padding(4), mygostyle.Gap(2)).Children(func() {
			for _, mode := range replayModes {
				row := m.row(paperChoice(t, k, "replay-mode-"+mode.key, lang.T(mode.name), mode.key == a.set.ReplayMode, false))
				if a.phone {
					row.Style(mygostyle.Height(40))
				}
				row.OnClick(func() {
					a.setPopup(&r.modeMenu, false)
					a.on(owner, func() { a.beginReplay(mode.key, r.loops()) })
				})
			}
			if alone {
				row := m.row(paperChoice(t, k, "replay-mode-loop", lang.T("区间循环"), r.loops(), len(a.loaded()) < 3))
				if a.phone {
					row.Style(mygostyle.Height(40))
				}
				row.OnClick(func() {
					a.setPopup(&r.modeMenu, false)
					a.on(owner, a.toggleReplayLoop)
				})
			}
		})
	})
	return b
}
