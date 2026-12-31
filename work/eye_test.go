package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

// The eye beside the market's name takes the bars off the chart and a second
// click brings them back; the object tree's says and does the same, and the
// choice is kept.
func TestEyeHidesBars(t *testing.T) {
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Chart.Volume = false
	tt := newTester(a, true)
	// bars counts the plot's pixels in the candles' colors.
	bars := func() (n int) {
		tt.MoveTo(testPoint(1, 1)) // the crosshair covers some
		tt.Frame()
		img, plot := tt.Image(), a.cell.chartEl.Bounds()
		for y := int(plot.Y) + 60; y < int(plot.Y+a.plotH); y++ {
			for x := int(plot.X); x < int(plot.X+a.plotW); x++ {
				c := img.RGBAAt(x, y)
				if hex := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B); hex == barUp || hex == barDown {
					n++
				}
			}
		}
		return n
	}
	shown := bars()
	if shown == 0 {
		t.Fatal("no bars at first")
	}
	shot(t, tt, "eye-shown")
	click(t, tt, "隐藏K线")
	shot(t, tt, "eye-hidden")
	if n := bars(); n != 0 || !loadSettings(a.file).Charts[0].BarsHidden {
		t.Fatalf("hidden: %d of %d pixels of bars left", n, shown)
	}
	a.openTree()
	tt.Frame()
	tt.Frame()
	shot(t, tt, "eye-tree")
	row := findBounds(t, tt, "K线")
	tt.ClickAt(testPoint(row.X+row.W-12-11, row.Y+row.H/2))
	tt.Frame()
	click(t, tt, "关闭对象树")
	if n := bars(); n != shown || a.barsHidden {
		t.Fatalf("shown again from the tree: %d pixels of bars, %d at first", n, shown)
	}
}
