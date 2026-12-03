package main

import (
	"candle/lang"
	"fmt"
	"github.com/egoist/mygo/ui"
)

var chanIndicator = indKind{
	key: "chan", short: "Chan", name: "缠论结构", alias: "缠论 分型 笔 线段 中枢 chanlun chan theory", category: "趋势", decimals: -1,
	params: []paramDef{
		{name: "笔规则", kind: paramChoice, opts: []option{{"0", "新笔"}, {"1", "老笔"}}},
		{name: "显示分型", kind: paramBool, def: 1},
		{name: "显示笔", kind: paramBool, def: 1},
		{name: "显示线段", kind: paramBool, def: 1},
		{name: "显示笔中枢", kind: paramBool, def: 1},
		{name: "显示线段中枢", kind: paramBool, def: 1},
		{name: "显示类三买卖", kind: paramBool, def: 1},
		{name: "显示预判价位", kind: paramBool, def: 1},
	},
}

func chanShowCallouts(params []float64) bool {
	return len(params) <= 7 || params[7] != 0
}

func drawChan(cv canvas, chart *chanChart, params []float64, price func(float64) string) {
	pen, segment := ui.Hex("#4285df"), ui.Hex("#e49d27")
	zones := func(items []chanZone, color ui.Color) {
		for _, z := range items {
			if z.first > cv.to || z.last < cv.from {
				continue
			}
			y := cv.y(z.high)
			box := ui.Rect{X: cv.x(z.first), Y: y, W: cv.x(z.last) - cv.x(z.first), H: cv.y(z.low) - y}
			cv.p.Fill(box, color.Alpha(0.12), 0)
			style := lineSolid
			if z.broken {
				style = lineDashed
			}
			strokeBox(cv.p, box, cv.px, color.Alpha(0.7), style)
		}
	}
	legs := func(items []chanLeg, color ui.Color, width float32) {
		for _, l := range items {
			if l.from.i > cv.to || l.to.i < cv.from {
				continue
			}
			style := lineSolid
			if !l.confirmed {
				style = lineDashed
			}
			strokeLine(cv.p, cv.x(l.from.i), cv.y(l.from.price), cv.x(l.to.i), cv.y(l.to.price), width, color, style)
		}
	}
	if params[4] != 0 {
		zones(chart.penZones, pen)
	}
	if params[5] != 0 {
		zones(chart.segmentZones, segment)
	}
	if params[2] != 0 {
		legs(chart.pens, pen, 1.1)
	}
	if params[3] != 0 {
		legs(chart.segments, segment, 1.8)
	}

	// Segment center labels have priority when the two layers overlap.
	var occupied []ui.Rect
	labels := func(items []chanZone, color ui.Color, prefix string) {
		for i, z := range items {
			if z.first > cv.to || z.last < cv.from {
				continue
			}
			left := max(cv.r.X, cv.x(max(z.first, cv.from)))
			right := min(cv.r.X+cv.r.W, cv.x(min(z.last, cv.to)))
			top := max(cv.r.Y, cv.y(z.high))
			bottom := min(cv.r.Y+cv.r.H, cv.y(z.low))
			if right <= left || bottom <= top {
				continue
			}
			code := fmt.Sprintf("%s%d", lang.T(prefix), i+1)
			upper := fmt.Sprintf("%s · %s %s", code, lang.T("上沿 ZG"), price(z.high))
			lower := fmt.Sprintf("%s %s", lang.T("下沿 ZD"), price(z.low))
			first, second := span(upper, 12, color, 0), span(lower, 12, color, 0)
			w1, h1 := cv.p.MeasureText(0, first)
			w2, h2 := cv.p.MeasureText(0, second)
			width, height := max(w1, w2), h1+h2
			full := right-left >= width+10 && bottom-top >= height+6
			if !full {
				first = span(code, 12, color, 600)
				width, height = cv.p.MeasureText(0, first)
				if right-left < max(40, width+10) || bottom-top < height+4 {
					continue
				}
			}
			area := ui.Rect{X: left + 5, Y: top + 2, W: width, H: height}
			overlaps := false
			for _, other := range occupied {
				if area.X < other.X+other.W+6 && area.X+area.W+6 > other.X && area.Y < other.Y+other.H+4 && area.Y+area.H+4 > other.Y {
					overlaps = true
					break
				}
			}
			if overlaps {
				continue
			}
			occupied = append(occupied, area)
			cv.p.RichText(area.X, area.Y, 0, first)
			if full {
				cv.p.RichText(area.X, area.Y+h1, 0, second)
			}
		}
	}
	if params[5] != 0 {
		labels(chart.segmentZones, segment, "段")
	}
	if params[4] != 0 {
		labels(chart.penZones, pen, "笔")
	}
	if params[6] != 0 {
		for _, z := range chart.segmentZones {
			if z.candidate == nil || z.candidate.i < cv.from || z.candidate.i > cv.to {
				continue
			}
			txt, color, offset := "类三卖候选", ui.Hex(barDown), float32(-16)
			if z.candidate.price > z.high {
				txt, color, offset = "类三买候选", ui.Hex(barUp), 4
			}
			cv.p.RichText(cv.x(z.candidate.i), cv.y(z.candidate.price)+offset, 0, span(lang.T(txt), 11, color, 0))
		}
	}
	if params[1] != 0 {
		for _, f := range chart.pivots {
			if f.i < cv.from || f.i > cv.to {
				continue
			}
			c := ui.Hex(barUp)
			if f.top {
				c = ui.Hex(barDown)
			}
			var path ui.Path
			cv.p.FillPath(path.Circle(cv.x(f.i), cv.y(f.price), 2.4), c)
		}
	}
}
