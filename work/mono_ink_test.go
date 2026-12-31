package main

import (
	"testing"

	"candle/market"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// With 白涨黑跌 the rising candles are white and the falling black, one of
// them the background's color: a long's entry, take-profit and stop lines
// are drawn in the theme's green and red all the same, not in the candles'
// colors. The left half only: the tags at the right have colored text
// either way.
func TestPaperLinesShowInMono(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp()
		a.set.DrawTools = false
		a.set.Chart.mono(dark)
		tt := newTester(a, dark)
		click(t, tt, "工具")
		click(t, tt, "模拟交易")
		click(t, tt, "买入")
		acct := &a.set.Paper.Acct
		entry := acct.only().Entry
		if acct.only().Side != 1 {
			t.Fatalf("after 买入: %+v", acct.only())
		}
		tp, sl := entry*1.004, entry*0.996
		acct.Positions[0].TP, acct.Positions[0].SL = tp, sl
		a.publishUI()
		a.cell.repaintData()
		tt.MoveTo(testPoint(1319, 819))
		tt.Frame()
		tt.Frame()
		shot(t, tt, map[bool]string{false: "mono-paper-lines-light", true: "mono-paper-lines-dark"}[dark])
		k := paletteFor(dark)
		for _, l := range []struct {
			name  string
			price float64
			want  mygostyle.Color
		}{{"entry", entry, k.up}, {"take profit", tp, k.up}, {"stop loss", sl, k.down}} {
			y := chartTop(a) + a.shown.y(l.price, a.axis)
			if px := inkIn(tt, ui.Rect{X: chartLeft(a) + 4, Y: y - 2, W: a.plotW / 2, H: 5}, l.want); px < 100 {
				t.Errorf("dark %v: the %s line at y=%.1f: %d pixels of its color", dark, l.name, y, px)
			}
		}
	}
}

// The bars chart draws rising and falling bars in the candles' colors, not
// in those of the labels and text, which 白涨黑跌 keeps green and red (#303).
// A color lost on the background gives way to its border's or, where both
// borders are one color, to grey: rising and falling still differ.
func TestBarsTakeTheCandlesColors(t *testing.T) {
	white, black, grey := mygostyle.Hex("#ffffff"), mygostyle.Hex("#000000"), mygostyle.Hex("#5d606b")
	blue, orange := mygostyle.Hex("#2196f3"), mygostyle.Hex("#ff9800")
	own := func(up, down, edgeUp, edgeDown mygostyle.Color) func(*style, bool) {
		return func(st *style, dark bool) {
			st.mono(dark)
			st.Up, st.Down, st.BorderUp, st.BorderDown = hexColor(up), hexColor(down), hexColor(edgeUp), hexColor(edgeDown)
		}
	}
	for _, c := range []struct {
		name     string
		dark     bool
		set      func(*style, bool)
		up, down mygostyle.Color
	}{
		{"the theme's, dark", true, func(*style, bool) {}, themePalette(true).up, themePalette(true).down},
		{"white and black, dark", true, (*style).mono, white, themePalette(true).muted},
		{"white and black, light", false, (*style).mono, themePalette(false).muted, black},
		{"white and grey", true, own(white, grey, white, grey), white, grey},
		{"lost, with borders", true, own(black, black, blue, orange), blue, orange},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := testApp()
			st := &a.set.Chart
			c.set(st, c.dark)
			st.Type, st.Volume, st.LastPrice = "bars", false, "none"
			st.Title, st.Values, st.Change = false, false, false
			a.bars = make([]market.Bar, 60)
			for i := range a.bars {
				b := market.Bar{T: int64(i) * 3600000, O: 100, H: 110, L: 90, C: 102, V: 1}
				if i%2 == 1 {
					b.O, b.C = b.C, b.O
				}
				a.bars[i] = b
			}
			tt := newTester(a, c.dark)
			defer tt.Close()
			tt.Frame()
			shot(t, tt, "bars-"+c.name)
			// The stretch of a bar above its ticks is one line in its color.
			top, bottom := a.shown.y(109, a.axis), a.shown.y(103, a.axis)
			for i, want := range map[int]mygostyle.Color{40: c.up, 41: c.down} {
				x := chartLeft(a) + a.view.x(i, a.plotW, len(a.bars))
				if px := inkIn(tt, ui.Rect{X: x - 2, Y: chartTop(a) + top, W: 4, H: bottom - top}, want); px < int(bottom-top)-2 {
					t.Errorf("bar %d: %d of %.0f pixels in %v", i, px, bottom-top, want)
				}
			}
		})
	}
}
