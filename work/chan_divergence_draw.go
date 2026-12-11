package main

import (
	"candle/chanlun"
	"candle/lang"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func chanShowDivergence(params []float64) bool {
	return len(params) <= 8 || params[8] != 0
}

func chanDivergenceLabel(s chanlun.DivergenceSignal) string {
	if s.Trend {
		if s.Top {
			return "顶背驰信号"
		}
		return "底背驰信号"
	}
	if s.Top {
		return "顶部力度减弱"
	}
	return "底部力度减弱"
}

// Draw at the historical segment endpoint, after its confirmation is visible.
// Keep labels inside the plot even at the top and bottom price extremes.
func drawChanDivergence(cv canvas, signals []chanlun.DivergenceSignal) {
	var occupied []ui.Rect
	for _, s := range signals {
		if s.Index < cv.from || s.Index > cv.to {
			continue
		}
		x, y := cv.x(s.Index), cv.y(s.Price)
		if y < cv.r.Y || y > cv.r.Y+cv.r.H {
			continue
		}
		color := mygostyle.Hex(barUp)
		if s.Top {
			color = mygostyle.Hex(barDown)
		}
		label := span(lang.T(chanDivergenceLabel(s)), 12, color, 500)
		w, h := paintTextSize(cv.p, 0, label)
		w, h = w+12, h+6
		if w > cv.r.W || h+4 > cv.r.H {
			continue
		}
		left := max(cv.r.X, min(x-w/2, cv.r.X+cv.r.W-w))
		top := y + 9
		if s.Top {
			top = y - h - 9
		}
		top = max(cv.r.Y+2, min(top, cv.r.Y+cv.r.H-h-2))
		box := ui.Rect{X: left, Y: top, W: w, H: h}
		overlap := false
		for _, prev := range occupied {
			if meets(box, prev) {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		occupied = append(occupied, box)
		edge := box.Y
		if s.Top {
			edge = box.Y + box.H
		}
		strokeLine(cv.p, x, y, max(left, min(x, left+w)), edge, 1, color, lineSolid)
		cv.p.Fill(box, cv.k.bg, 3)
		cv.p.Fill(box, color.Alpha(0.10), 3)
		strokeBox(cv.p, box, 1, color.Alpha(0.65), lineSolid)
		cv.p.RichText(left+6, top+3, 0, label)
	}
}
