package main

import (
	"candle/market"
	"github.com/egoist/mygo/ui"
	mygostyle "github.com/egoist/mygo/style"
)

// hubSessionColor returns the tint for a Longbridge Hub trading session label.
func hubSessionColor(session string, dark bool) mygostyle.Color {
	switch session {
	case "Pre":
		return preColor.Alpha(0.07)
	case "Post":
		return postColor.Alpha(0.07)
	case "Overnight":
		return overnightColor.Alpha(0.07)
	}
	return mygostyle.Color{}
}

func hasExplicitSession(bars []market.Bar, from, to int) bool {
	for i := from; i <= to; i++ {
		if bars[i].Session != "" {
			return true
		}
	}
	return false
}

func drawSessionBands(p *ui.Painter, plot ui.Rect, bars []market.Bar, from, to int, v view, n int, background mygostyle.Color) {
	dark := 299*int(background.R)+587*int(background.G)+114*int(background.B) < 128000
	p.Clip(plot, 0, func() {
		for i := from; i <= to; {
			session := bars[i].Session
			j := i + 1
			for j <= to && bars[j].Session == session {
				j++
			}
			color := hubSessionColor(session, dark)
			if color.A > 0 {
				left := plot.X + v.x(i, plot.W, n) - v.spacing/2
				right := plot.X + v.x(j-1, plot.W, n) + v.spacing/2
				p.Fill(ui.Rect{X: left, Y: plot.Y, W: right - left, H: plot.H}, color, 0)
			}
			i = j
		}
	})
}
