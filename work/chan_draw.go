package main

import (
	"candle/lang"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const forkChanKind = "chan_pine"

var chanIndicator = indKind{
	key: forkChanKind, short: "Chan Structure", name: "缠论结构", alias: "缠论 分型 笔 线段 中枢 chanlun chan theory", category: structureCategory, decimals: -1,
	params: []paramDef{
		{name: "笔规则", kind: paramChoice, opts: []option{{"0", "新笔"}, {"1", "老笔"}}},
		{name: "显示分型", kind: paramBool, def: 1},
		{name: "显示笔", kind: paramBool, def: 1},
		{name: "显示线段", kind: paramBool, def: 1},
		{name: "显示笔中枢", kind: paramBool, def: 1},
		{name: "显示线段中枢", kind: paramBool, def: 1},
		{name: "显示类三买卖", kind: paramBool, def: 1},
		{name: "显示预判价位", kind: paramBool, def: 1},
		{name: "显示力度减弱与背驰", kind: paramBool, def: 1},
		{name: "显示中枢突破VWAP", kind: paramBool, def: 0},
	},
}

func chanShowCallouts(params []float64) bool {
	return len(params) <= 7 || params[7] != 0
}

func drawChan(cv canvas, chart *chanChart, params []float64, price func(float64) string) {
	pen, segment := s.Hex("#4285df"), s.Hex("#e49d27")
	zones := func(items []chanZone, color s.Color) {
		for _, z := range items {
			if z.First > cv.to || z.Last < cv.from {
				continue
			}
			y := cv.y(z.High)
			box := ui.Rect{X: cv.x(z.First), Y: y, W: cv.x(z.Last) - cv.x(z.First), H: cv.y(z.Low) - y}
			cv.p.Fill(box, color.Alpha(0.12), 0)
			style := lineSolid
			if z.Broken {
				style = lineDashed
			}
			strokeBox(cv.p, box, cv.px, color.Alpha(0.7), style)
		}
	}
	legs := func(items []chanLeg, color s.Color, width float32) {
		for _, l := range items {
			if l.From.Index > cv.to || l.To.Index < cv.from {
				continue
			}
			style := lineSolid
			if !l.Confirmed {
				style = lineDashed
			}
			strokeLine(cv.p, cv.x(l.From.Index), cv.y(l.From.Price), cv.x(l.To.Index), cv.y(l.To.Price), width, color, style)
		}
	}
	if params[4] != 0 {
		zones(chart.PenZones, pen)
	}
	if params[5] != 0 {
		zones(chart.SegmentZones, segment)
	}
	if params[2] != 0 {
		legs(chart.Pens, pen, 1.1)
	}
	if params[3] != 0 {
		legs(chart.Segments, segment, 1.8)
	}

	// Segment center labels have priority when the two layers overlap.
	var occupied []ui.Rect
	labels := func(items []chanZone, color s.Color, prefix string) {
		for i, z := range items {
			if z.First > cv.to || z.Last < cv.from {
				continue
			}
			left := max(cv.r.X, cv.x(max(z.First, cv.from)))
			right := min(cv.r.X+cv.r.W, cv.x(min(z.Last, cv.to)))
			top := max(cv.r.Y, cv.y(z.High))
			bottom := min(cv.r.Y+cv.r.H, cv.y(z.Low))
			if right <= left || bottom <= top {
				continue
			}
			code := fmt.Sprintf("%s%d", lang.T(prefix), i+1)
			upper := fmt.Sprintf("%s · %s %s", code, lang.T("上沿 ZG"), price(z.High))
			lower := fmt.Sprintf("%s %s", lang.T("下沿 ZD"), price(z.Low))
			first, second := span(upper, 12, color, 0), span(lower, 12, color, 0)
			w1, h1 := paintTextSize(cv.p, 0, first)
			w2, h2 := paintTextSize(cv.p, 0, second)
			width, height := max(w1, w2), h1+h2
			full := right-left >= width+10 && bottom-top >= height+6
			if !full {
				first = span(code, 12, color, 600)
				width, height = paintTextSize(cv.p, 0, first)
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
		labels(chart.SegmentZones, segment, "段")
	}
	if params[4] != 0 {
		labels(chart.PenZones, pen, "笔")
	}
	if params[6] != 0 {
		for _, z := range chart.SegmentZones {
			if z.Candidate == nil || z.Candidate.Index < cv.from || z.Candidate.Index > cv.to {
				continue
			}
			txt, color, offset := "类三卖候选", s.Hex(barDown), float32(-16)
			if z.Candidate.Price > z.High {
				txt, color, offset = "类三买候选", s.Hex(barUp), 4
			}
			cv.p.RichText(cv.x(z.Candidate.Index), cv.y(z.Candidate.Price)+offset, 0, span(lang.T(txt), 11, color, 0))
		}
	}
	if params[1] != 0 {
		for _, f := range chart.Pivots {
			if f.Index < cv.from || f.Index > cv.to {
				continue
			}
			c := s.Hex(barUp)
			if f.Top {
				c = s.Hex(barDown)
			}
			var path ui.Path
			cv.p.FillPath(path.Circle(cv.x(f.Index), cv.y(f.Price), 2.4), c)
		}
	}
}
