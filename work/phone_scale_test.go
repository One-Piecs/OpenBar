package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPhoneAutoScaleIsVisibleAndTappableWithoutHover(t *testing.T) {
	for _, size := range []ui.Size{{Width: 393, Height: 759}, {Width: 734, Height: 372}} {
		a, tt := phoneApp(size.Width, size.Height)
		cl := a.cells[0]
		auto := findBounds(t, tt, "自动")
		if inkBox(tt.Image(), auto)[1] <= 4 {
			t.Fatalf("auto-scale button is hidden without hover at %v", size)
		}
		point := testPoint(auto.X+auto.W/2, auto.Y+auto.H/2)
		tap(tt, point)
		tt.Frame()
		if !cl.scale.manual {
			t.Fatalf("tapping auto-scale did not hold prices at %v", size)
		}
		tap(tt, point)
		tt.Frame()
		if cl.scale.manual {
			t.Fatalf("tapping auto-scale did not restore automatic prices at %v", size)
		}
	}
}
