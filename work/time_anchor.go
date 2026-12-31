package main

import (
	"math"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The input.time's of the indicator selected by its legend row stand on the
// chart as lines to drag to another bar, as TradingView's: the same values
// its settings have.

// timeAnchor is input.time n of the indicator selected, its line at x and
// the grip on it at y, both in the chart.
type timeAnchor struct {
	n    int
	name string
	ms   float64
	x, y float32
}

// timeAnchors are those of the indicator selected, none while it is hidden.
func (a *application) timeAnchors(m mapper) (out []timeAnchor) {
	ind := a.indicatorByID(a.indSel)
	if !a.indShown(ind) {
		return nil
	}
	kind, _ := kindOf(ind.Kind)
	for n, pd := range kind.times {
		if ms := a.timeInUse(ind.ID, n); !math.IsNaN(ms) {
			y := (a.boxH - timeH) * float32(n+1) / float32(len(kind.times)+1) // apart, even on one bar
			out = append(out, timeAnchor{n, lang.T(pd.name), ms, m.x(int64(ms)), y})
		}
	}
	return out
}

// timeAnchorAt is the input.time whose line is at x, y, of several the one
// whose grip is nearest.
func (a *application) timeAnchorAt(x, y float32) (n int, ok bool) {
	if a.tool != "" || a.creating != nil || a.ruler.state != rulerOff || x < 0 || x >= a.plotW || y >= a.boxH-timeH {
		return 0, false
	}
	best := float32(math.Inf(1))
	for _, an := range a.timeAnchors(a.mapper()) {
		if d := abs32(an.y - y); abs32(an.x-x) <= handleRadius+a.reach()/2 && d < best {
			n, ok, best = an.n, true, d
		}
	}
	return n, ok
}

// timeAnchorInput is the pointer on those lines: one dragged goes from bar to bar,
// the indicator worked out anew at each, and is saved as it is let go.
func (a *application) timeAnchorInput(ev ui.PointerEvent) bool {
	if ev.Kind == ui.PointerPress {
		n, ok := a.timeAnchorAt(ev.X, ev.Y)
		if !ok || ev.Button != 0 {
			return false
		}
		a.drag, a.timeGrab, a.pressX, a.dragged = dragTime, n, ev.X, false
		return true
	}
	if a.drag != dragTime {
		return false
	}
	if ev.Kind != ui.PointerMove || ev.Button != 0 { // let go, here or somewhere we did not hear of
		a.drag = dragNone
		if a.dragged {
			a.save()
		}
		return true
	}
	a.dragged = a.dragged || abs32(ev.X-a.pressX) > 3
	if !a.dragged {
		return true
	}
	m := a.mapper()
	to := m.timeAt(math.Round(float64(m.v.index(min(max(ev.X, 0), m.w), m.w, len(m.bars)))))
	for _, an := range a.timeAnchors(m) {
		if an.n == a.timeGrab && an.ms != float64(to) {
			ind := a.indicatorByID(a.indSel)
			kind, _ := kindOf(ind.Kind)
			ind.setTime(kind, an.n, to)
			a.refreshIndicator()
			a.publishUI()
		}
	}
	return true
}

// drawTimeAnchors draws the lines down the chart r, each with its grip, its
// input's name and, on the time axis, its time.
func (a *application) drawTimeAnchors(p *ui.Painter, r ui.Rect, m mapper, k palette) {
	st, bottom, right := &a.set.Chart, r.Y+r.H-timeH, r.X+m.w
	ink := onColor(k.accent)
	for _, an := range a.timeAnchors(m) {
		if an.x < 0 || an.x >= m.w {
			continue
		}
		x, y := midPixel(r.X+an.x, p.Scale()), r.Y+an.y
		p.Line(x, r.Y, x, bottom, 1.5, k.accent)
		grip := ui.Rect{X: x - handleRadius, Y: y - handleRadius, W: 2 * handleRadius, H: 2 * handleRadius}
		p.Fill(grip, k.bg, handleRadius)
		p.Border(grip, k.accent, 1.5, handleRadius)

		if an.name != "" {
			name := span(shorten(an.name, 40), 12, ink, 600)
			w, _ := paintTextSize(p, 0, name)
			w += 12
			left := x + handleRadius + 5
			if left+w > right-4 {
				left = x - handleRadius - 5 - w
			}
			p.Fill(ui.Rect{X: left, Y: y - 10, W: w, H: 20}, k.accent, 4)
			label(p, left+6, y, name, alignStart)
		}

		at := span(st.crossTime(int64(an.ms), m.iv), float32(st.TextSize)+0.5, ink, 0)
		w, _ := paintTextSize(p, 0, at)
		left := min(max(x-w/2-8, r.X), right-w-16)
		p.Fill(ui.Rect{X: left, Y: bottom + 3, W: w + 16, H: timeH - 6}, k.accent, 2)
		label(p, left+8, bottom+timeH/2, at, alignStart)
	}
}
