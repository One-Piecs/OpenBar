package main

import "testing"

func TestObjectTreeLongIndicatorControlsRemainUsable(t *testing.T) {
	for _, kind := range []string{"accum_pro", "ma_system"} {
		t.Run(kind, func(t *testing.T) {
			a := withIndicators(kind)
			a.indicators[0].Hidden = true
			tt := newTester(a, true)
			defer tt.Close()
			a.openTree()
			tt.Frame()
			tt.Frame()
			panel := findBounds(t, tt, "对象树")
			for _, label := range []string{"显示指标", "指标设置", "删除指标"} {
				b := findBounds(t, tt, label)
				if !containsBounds(panel, b) {
					t.Fatalf("%s outside panel: %v panel %v", label, b, panel)
				}
			}
			click(t, tt, "显示指标")
			if a.indicators[0].Hidden {
				t.Fatal("indicator remained hidden")
			}
			click(t, tt, "指标设置")
			if !a.indDialog {
				t.Fatal("settings did not open")
			}
			a.closeIndicator(false)
			a.openTree()
			tt.Frame()
			click(t, tt, "删除指标")
			if len(a.indicators) != 0 {
				t.Fatal("indicator was not deleted")
			}
		})
	}
}
