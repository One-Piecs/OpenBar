package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLandscapePhoneIntervalFollowsTouchSelection(t *testing.T) {
	set := defaultSettings()
	set.FavIntervals = []string{"5m"}
	a := testAppFrom(set)
	a.mobile, a.set.DrawTools = true, false
	tt := ui.NewTester(func() { a.render() }, 734, 372)
	tt.SetInsets(0, 62, 21, 62)
	tt.Frame()
	tt.Frame()

	tapLabel := func(label string) {
		r := findBounds(t, tt, label)
		tap(tt, ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	}
	if _, shown := tt.Find(onBarName("1小时")); !shown {
		t.Fatal("the active non-favorite interval should appear in the header")
	}
	tapLabel(onBarName("5分"))
	if a.interval != "5m" {
		t.Fatalf("tapping the landscape favorite selected %s, want 5m", a.interval)
	}
	if _, shown := tt.Find(onBarName("1小时")); shown {
		t.Fatal("the landscape header kept the previous non-favorite interval")
	}

	tapLabel("切换周期")
	tapLabel("1分")
	if a.interval != "1m" {
		t.Fatalf("tapping the landscape menu selected %s, want 1m", a.interval)
	}
	r := findBounds(t, tt, onBarName("1分"))
	if r.Y >= phoneHeadH {
		t.Fatalf("1m landed outside the landscape header: %+v", r)
	}

	tapLabel(onBarName("5分"))
	if _, shown := tt.Find(onBarName("1分")); a.interval != "5m" || shown {
		t.Fatalf("back on favorite 5m: active interval %s, old non-favorite visible %t", a.interval, shown)
	}
}
