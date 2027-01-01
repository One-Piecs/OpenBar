package main

import (
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func dragPlotWith(tt *ui.Tester, a *application, mods ui.Modifiers, x0, y0, x1, y1 float32) {
	feedPlot(tt, a, ui.PointerEvent{Kind: ui.PointerPress, X: x0, Y: y0, Clicks: 1, Mods: mods})
	feedPlot(tt, a, ui.PointerEvent{Kind: ui.PointerMove, X: (x0 + x1) / 2, Y: (y0 + y1) / 2, Mods: mods})
	feedPlot(tt, a, ui.PointerEvent{Kind: ui.PointerMove, X: x1, Y: y1, Mods: mods})
	feedPlot(tt, a, ui.PointerEvent{Kind: ui.PointerRelease, X: x1, Y: y1, Mods: mods})
	a.publishUI()
	tt.Frame()
	tt.Frame()
}

// Alt or Cmd and a click takes drawings in and out of the selection, a drag
// from an empty place those its box touches; they move, change and go
// together, each in one step to undo, a locked one keeping its place.
func TestDrawingGroup(t *testing.T) {
	a, tt := drawApp(t)
	a.set.Drawings = map[string][]drawing{}
	m := a.mapper()
	line := func(kind string, pts ...[2]float32) int64 {
		d := a.newDrawing(kind, a.newID(), len(pts))
		for i, p := range pts {
			d.Pts[i] = m.snap(p[0], p[1], magnet{})
		}
		a.setDrawings(append(drawings(a), d))
		return d.ID
	}
	trend := line("trend", [2]float32{100, 200}, [2]float32{260, 260})
	level := line("hline", [2]float32{500, 330})
	rect := line("rect", [2]float32{330, 160}, [2]float32{450, 230})
	far := line("trend", [2]float32{560, 440}, [2]float32{700, 470})
	a.drawingByID(rect).Locked = true
	is := func(what string, want ...int64) {
		t.Helper()
		got := slices.Clone(a.selectedIDs())
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %v selected, want %v", what, got, want)
		}
	}
	mid := func(id int64) (x, y float32) { // on the line, off its grips
		d := a.drawingByID(id)
		x0, y0 := a.mapper().xy(d.Pts[0])
		x1, y1 := a.mapper().xy(d.Pts[1])
		return (x0 + x1) / 2, (y0 + y1) / 2
	}

	x, y := mid(trend)
	clickWith(tt, a, 0, x, y)
	clickWith(tt, a, ui.Alt, 620, 330)
	is("Alt and a click", trend, level)
	clickWith(tt, a, ui.Cmd, 390, 195)
	is("Cmd and a click on a locked one", trend, level, rect)
	clickWith(tt, a, ui.Cmd, 390, 195)
	is("again", trend, level)
	clickWith(tt, a, 0, 620, 60)
	is("a click on nothing")

	offset := a.view.offset
	at := func(x, y float32) ui.Point { return testPoint(win(a, x, y)) }
	tt.HoldModifiers(ui.Alt)
	tt.Press(at(60, 140), ui.Alt)
	tt.MoveTo(at(200, 200))
	tt.MoveTo(at(480, 360))
	tt.Frame()
	shot(t, tt, "drawing-box")
	tt.Release(at(480, 360))
	tt.HoldModifiers(0)
	tt.Frame()
	tt.Frame()
	is("a box", trend, level, rect)
	shot(t, tt, "drawing-group")
	if a.view.offset != offset {
		t.Fatal("the box panned the chart")
	}

	before := cloneDrawings(drawings(a))
	steps := len(a.undo)
	x, y = mid(trend)
	dragPlotWith(tt, a, 0, x, y, x+3*a.view.spacing, y+40)
	is("dragged", trend, level, rect)
	shift := func(i int) (bars, price float64) {
		m := a.mapper()
		return m.idx(drawings(a)[i].Pts[0].T) - m.idx(before[i].Pts[0].T), drawings(a)[i].Pts[0].P - before[i].Pts[0].P
	}
	b0, p0 := shift(0)
	b1, p1 := shift(1)
	if b0 != 3 || b1 != 3 || p0 >= 0 || math.Abs(p0-p1) > 0.01 {
		t.Fatalf("moved %v bars, %v and %v bars, %v", b0, p0, b1, p1)
	}
	if !slices.Equal(drawings(a)[2].Pts, before[2].Pts) || !slices.Equal(drawings(a)[3].Pts, before[3].Pts) || len(a.undo) != steps+1 {
		t.Fatalf("the locked one or the one outside moved, or %d steps were made", len(a.undo)-steps)
	}
	press(tt, ui.Cmd, ui.KeyZ)
	if b, p := shift(0); b != 0 || p != 0 || !slices.Equal(drawings(a)[1].Pts, before[1].Pts) {
		t.Fatal("one undo does not put the group back")
	}

	click(t, tt, "画线颜色")
	click(t, tt, "#F23645")
	press(tt, 0, ui.KeyEscape)
	for _, id := range []int64{trend, level, rect} {
		if c := a.drawingByID(id).Color; c != hx("#F23645") {
			t.Fatalf("%d is %v", id, c)
		}
	}
	if a.drawingByID(far).Color == hx("#F23645") || len(a.undo) != steps+1 {
		t.Fatalf("the color went further, or made %d steps", len(a.undo)-steps)
	}
	is("colored", trend, level, rect)

	press(tt, 0, ui.KeyDelete)
	if ds := drawings(a); len(ds) != 2 || ds[0].ID != rect || ds[1].ID != far {
		t.Fatalf("Delete left %+v", ds)
	}
	press(tt, ui.Cmd, ui.KeyZ)
	if len(drawings(a)) != 4 {
		t.Fatalf("one undo brings back %d", len(drawings(a)))
	}
	a.selectDrawings(trend, far)
	a.publishUI()
	tt.Frame()
	press(tt, 0, ui.KeyEscape)
	is("Escape")
}
