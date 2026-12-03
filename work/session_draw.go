package main

import (
	"candle/market"
	"github.com/egoist/mygo/ui"
)

// Session colors follow trend-workbench's light and dark chart palettes.
func sessionColor(session string, dark bool) ui.Color {
	if dark {
		switch session {
		case "Pre":
			return ui.RGBA(132, 180, 255, 0.07)
		case "Post":
			return ui.RGBA(226, 183, 100, 0.08)
		case "Overnight":
			return ui.RGBA(200, 151, 255, 0.07)
		}
	} else {
		switch session {
		case "Pre":
			return ui.RGBA(39, 102, 164, 0.06)
		case "Post":
			return ui.RGBA(144, 99, 17, 0.07)
		case "Overnight":
			return ui.RGBA(105, 67, 164, 0.06)
		}
	}
	return ui.Color{}
}

func drawSessionBands(p *ui.Painter, plot ui.Rect, bars []market.Bar, from, to int, v view, n int, background ui.Color) {
	dark := 299*int(background.R)+587*int(background.G)+114*int(background.B) < 128000
	p.Clip(plot, 0, func() {
		for i := from; i <= to; {
			session := bars[i].Session
			j := i + 1
			for j <= to && bars[j].Session == session {
				j++
			}
			color := sessionColor(session, dark)
			if color.A > 0 {
				left := plot.X + v.x(i, plot.W, n) - v.spacing/2
				right := plot.X + v.x(j-1, plot.W, n) + v.spacing/2
				p.Fill(ui.Rect{X: left, Y: plot.Y, W: right - left, H: plot.H}, color, 0)
			}
			i = j
		}
	})
}
