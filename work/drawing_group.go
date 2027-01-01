package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// Several drawings selected at once: Alt or Cmd (Ctrl) and a click takes one
// in or out, and dragged from an empty place takes those in a box. They are
// the cell's group, which holds as long as sel, the one clicked last, is of it.

// selectedIDs are the IDs of the drawings selected.
func (a *application) selectedIDs() []int64 {
	switch {
	case a.sel == 0:
		return nil
	case slices.Contains(a.group, a.sel):
		return a.group
	}
	return []int64{a.sel}
}

// selectDrawings selects the drawings ids, none for none.
func (a *application) selectDrawings(ids ...int64) {
	a.sel, a.group, a.lastEdit = 0, ids, "" // its edits make steps of their own
	if n := len(ids); n > 0 {
		a.sel = ids[n-1]
	}
}

// selectPressed selects the drawing pressed, or keeps the group it is of.
func (a *application) selectPressed(id int64) {
	if !slices.Contains(a.selectedIDs(), id) {
		a.selectDrawings(id)
	}
	a.sel = id
}

// groupKey changes when the group, or what its bar shows of it, does.
func (a *application) groupKey() string {
	var key []byte
	for _, d := range a.grouped() {
		key = fmt.Appendf(key, "%d %v %v %d,", d.ID, d.Locked, d.Width, d.Style)
	}
	return string(key)
}

// grouped are the drawings selected together that the chart shows, nil when
// fewer than two are.
func (a *application) grouped() (ds []*drawing) {
	ids := a.selectedIDs()
	if len(ids) < 2 || a.set.HideDrawings {
		return nil
	}
	all := a.set.Drawings[a.symbol]
	for i := range all {
		if slices.Contains(ids, all[i].ID) && a.visible(&all[i]) {
			ds = append(ds, &all[i])
		}
	}
	if len(ds) < 2 {
		return nil
	}
	return ds
}

// toggled is the selection with the drawing id taken in, or out.
func (a *application) toggled(id int64) []int64 {
	out := slices.DeleteFunc(slices.Clone(a.selectedIDs()), func(p int64) bool { return p == id })
	if len(out) == len(a.selectedIDs()) {
		out = append(out, id)
	}
	return out
}

// boxStep is how far apart a box looks for drawings: near enough that no line
// runs between two places hits takes it from.
const boxStep = hitTolerance * 4 / 3

// drawingsIn are the drawings of m's pane with some part a click takes in the
// box between two corners.
func (a *application) drawingsIn(m mapper, x0, y0, x1, y1 float32) (ids []int64) {
	x0, x1, y0, y1 = min(x0, x1), max(x0, x1), min(y0, y1), max(y0, y1)
	ds := a.set.Drawings[a.symbol]
	for i := range ds {
		d := &ds[i]
		if a.set.HideDrawings || !a.inPane(d, m) {
			continue
		}
		hit := false
		for y := y0; !hit && y < y1+boxStep; y += boxStep {
			for x := x0; !hit && x < x1+boxStep; x += boxStep {
				hit = a.hits(m, d, min(x, x1), min(y, y1))
			}
		}
		if hit {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// endBox selects what the box dragged holds.
func (a *application) endBox(m mapper) {
	a.drag = dragNone
	a.selectDrawings(a.drawingsIn(m, a.pressX, a.pressY, a.dragX, a.dragY)...)
	a.publishUI()
}

// drawBox paints the box being dragged.
func (a *application) drawBox(p *ui.Painter, plot ui.Rect, k palette) {
	r := ui.Rect{X: plot.X + min(a.pressX, a.dragX), Y: plot.Y + min(a.pressY, a.dragY), W: abs32(a.dragX - a.pressX), H: abs32(a.dragY - a.pressY)}
	p.Fill(r, k.accent.Alpha(0.14), 0)
	p.Border(r, k.accent, 1, 0)
}

// drawGroup marks the drawings of the group in m's pane: their grips, a locked
// one's too, and a glow along the lines whose only grip may be out of sight.
func (a *application) drawGroup(p *ui.Painter, plot ui.Rect, m mapper, k palette) {
	for _, d := range a.grouped() {
		if !a.inPane(d, m) {
			continue
		}
		switch d.Kind {
		case "hline", "hray", "vline", "cross":
			glow := *d
			glow.Text, glow.Style = "", 0
			glow.Color, glow.Width = hexColor(k.accent.Alpha(0.35)), float64(lineWidth(d))+6
			a.drawOne(p, plot, m, k, &glow)
		}
		a.drawGrips(p, plot, m, k, d, grips(d), -1, false)
	}
}

// editGroup changes those of the group that can take the change, in one step
// to undo; changes under one key in a row make one (remember).
func (a *application) editGroup(key string, can func(*drawing) bool, change func(*drawing)) {
	a.remember(key)
	for _, d := range a.grouped() {
		if can(d) {
			change(d)
		}
	}
	a.save()
	a.publishUI()
	a.cell.repaintData()
}

func anyDrawing(*drawing) bool { return true }

// hasColor reports whether d takes a color of its own: a price range and a
// position take the up and down colors.
func hasColor(d *drawing) bool {
	price, _ := rangeAxes(d.Kind)
	return !price && !isPosition(d.Kind)
}

func takesLineStyle(d *drawing) bool { return hasLineStyle(d.Kind) }

// shared is what every one of ds reads, or none where they differ.
func shared[T comparable](ds []*drawing, read func(*drawing) T, none T) T {
	v := read(ds[0])
	for _, d := range ds {
		if read(d) != v {
			return none
		}
	}
	return v
}

// only are those of ds that can.
func only(ds []*drawing, can func(*drawing) bool) (out []*drawing) {
	for _, d := range ds {
		if can(d) {
			out = append(out, d)
		}
	}
	return out
}

// groupBarItems are the drawing bar's while several drawings are selected.
func (a *application) groupBarItems(t *ui.Theme, k palette, ds []*drawing, grip func()) {
	a.drawingBarRow(k, func() {
		grip()
		ui.Text(lang.F("已选 %d 条画线", len(ds))).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(s.Pad(0, 6, 0, 4).Logical()), s.SingleLine(true))
		if colored := only(ds, hasColor); len(colored) > 0 {
			color := func(d *drawing) s.Color { return drawColor(d, k) }
			mixed := shared(colored, color, s.Color{}) != color(colored[0])
			a.drawingColorControl(t, k, "画线颜色", color(colored[0]), mixed, func(h hexColor) {
				a.editGroup("color:group", hasColor, func(d *drawing) { d.Color = h })
			}, true, nil).Tooltip(lang.T("颜色"))
		}
		if lines := only(ds, takesLineStyle); len(lines) > 0 {
			a.drawingWidth(t, k, func() float64 {
				if lines := only(a.grouped(), takesLineStyle); len(lines) > 0 {
					return shared(lines, func(d *drawing) float64 { return float64(lineWidth(d)) }, 0)
				}
				return 0
			}, func(w float64) {
				a.editGroup("", takesLineStyle, func(d *drawing) { d.Width = w })
			})
			opts, cur := lineStyles, shared(lines, func(d *drawing) string { return strconv.Itoa(d.Style) }, "")
			if cur == "" {
				opts = append([]option{{"", "多种"}}, lineStyles...)
			}
			a.dropdown("画线线型", opts, cur, func(v string) {
				if style, err := strconv.Atoi(v); err == nil {
					a.editGroup("", takesLineStyle, func(d *drawing) { d.Style = style })
				}
			}).Style(s.Width(84), s.MinWidth(84)).Tooltip(lang.T("线型"))
		}
		locked := !slices.ContainsFunc(ds, func(d *drawing) bool { return !d.Locked })
		label, icon := "锁定选中的画线", unlockIcon
		if locked {
			label, icon = "解锁选中的画线", lockIcon
		}
		barButton(t, k, "drawing-lock", label, label, icon, locked).OnClick(func() {
			a.editGroup("", anyDrawing, func(d *drawing) { d.Locked = !locked })
		})
		barButton(t, k, "drawing-hide", "隐藏选中的画线", "隐藏选中的画线，在对象树里可以重新显示", eyeOffIcon, false).OnClick(func() {
			a.editGroup("", anyDrawing, func(d *drawing) { d.Hidden = true })
			a.selectDrawings()
			a.publishUI()
		})
		barButton(t, k, "drawing-delete", "删除选中的画线", withKey(lang.T("删除选中的画线，锁定的留下"), keyDelete.keys[0].String()), trashIcon, false).OnClick(a.deleteSelected)
	})
}

// dragStarted is the drawing id as it was when the drag began.
func (a *application) dragStarted(id int64) *drawing {
	i := slices.IndexFunc(a.dragBefore, func(d drawing) bool { return d.ID == id })
	return &a.dragBefore[i]
}

// moveGroup moves the group, but those locked, as far from where the drag
// began as the pointer is: by whole bars, and as far up or down.
func (a *application) moveGroup(ds []*drawing, bars int, dy float32) {
	for _, d := range ds {
		if m, ok := a.mapperOf(d); ok && !a.drawingLocked(d) {
			copy(d.Pts, m.move(a.dragStarted(d.ID).Pts, bars, dy))
			if d.Kind == "avwap" {
				clampAVWAPAnchor(d, m.bars)
			}
		}
	}
}

// clicking is whether a press on a drawing that a click would take in or out
// has not moved far enough to be a drag.
func (a *application) clicking(x, y float32) bool {
	if a.onClick != nil && math.Hypot(float64(x-a.pressX), float64(y-a.pressY)) > 3 {
		a.onClick = nil
	}
	return a.onClick != nil
}
