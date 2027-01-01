package main

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

var templateIcon = svg("<path d='M2.5 2.5h8l3 3v8h-11zM5 2.5v4h5v-4M5 13.5V10h6v3.5'/>")

// A template includes the tool's appearance, never a position's sizing or
// anything identifying the individual drawing.
func templateStyle(d drawing) drawing {
	d = styleOf(d)
	d.Account, d.Risk, d.RiskAmt = 0, 0, false
	d.OnlyOn = ""
	if hasLevels(d.Kind) && len(d.Levels) == 0 {
		d.Levels, d.OneColor = slices.Clone(fibLevels(&d)), true
	}
	return d
}

func (a *application) saveDrawingTemplate(name string, d drawing) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if a.set.DrawTemplates == nil {
		a.set.DrawTemplates = make(map[string]map[string]drawing)
	}
	if a.set.DrawTemplates[d.Kind] == nil {
		a.set.DrawTemplates[d.Kind] = make(map[string]drawing)
	}
	a.set.DrawTemplates[d.Kind][name] = templateStyle(d)
	a.save()
}

func (a *application) drawingTemplates(t *ui.Theme, k palette, b ui.Element, d *drawing, apply func(drawing), place ...ui.Placement) {
	open := ui.NewSignal(false)
	b.OnClick(func() { open.Set(!open.Peek()) })
	a.popover(b, open, func(panel ui.Element, m *menuKeys) {
		panel.Style(s.Width(276), s.Padding(6), s.Gap(4), s.Background(k.field), s.BorderColor(k.line))
		saved := a.set.DrawTemplates[d.Kind]
		naming := ui.NewSignal(false)
		ui.DynamicOn(naming.Get, func(edit bool) {
			if edit {
				name, focus := "", true
				taken := func(name string) bool {
					_, ok := saved[strings.TrimSpace(name)]
					return ok
				}
				nameRow(k, "drawing-template-name", &name, &focus, "模板名称", taken, func(keep bool) {
					open.Set(false)
					if keep {
						a.saveDrawingTemplate(name, *d)
					}
				})
				return
			}
			row := func(label string) ui.Element {
				return m.row(ui.Row().Label(label).Style(s.Width(s.Fill), s.Height(36), s.NoShrink(true), s.Align(s.Center), s.Padding(0, 8), s.Gap(8), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(k.hover))))
			}
			row(lang.T("另存为…")).OnClick(func() { naming.Set(true) }).Children(func() {
				ui.Text(lang.T("另存为…")).Style(s.FontSize(14), s.Grow(1))
				ui.Icon(plusIcon).Style(s.Width(16), s.Height(16), s.TextColor(t.Text))
			})
			if len(saved) == 0 {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(k.line))
			current := templateStyle(*d)
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(8, len(saved))*36)).Children(func() {
				for i, name := range slices.Sorted(maps.Keys(saved)) {
					style := saved[name]
					r := row(lang.F("套用模板 %s", name))
					match := reflect.DeepEqual(style, current)
					if match {
						r.Style(s.Background(k.chosen))
					}
					r.OnClick(func() {
						open.Set(false)
						if style.Kind != d.Kind || match {
							return
						}
						next := styleOf(style)
						next.ID, next.Pts, next.Locked, next.Text = d.ID, d.Pts, d.Locked, d.Text
						next.Hidden, next.Behind, next.Pane = d.Hidden, d.Behind, d.Pane
						next.Account, next.Risk, next.RiskAmt = d.Account, d.Risk, d.RiskAmt
						next.UnitsPerLot = d.UnitsPerLot
						if len(style.HideOn) == 0 {
							next.OnlyOn, next.HideOn = d.OnlyOn, slices.Clone(d.HideOn)
						}
						apply(next)
					})
					r.Children(func() {
						ui.Text(name).Style(s.FontSize(14), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(name)
						legendButton(t, k, "drawing-template-delete-"+strconv.Itoa(i), lang.F("删除模板 %s", name), trashIcon).OnClick(func() {
							open.Set(false)
							delete(saved, name)
							if len(saved) == 0 {
								delete(a.set.DrawTemplates, d.Kind)
							}
							a.save()
						})
					})
				}
			})
		})
	}, place...)
}
