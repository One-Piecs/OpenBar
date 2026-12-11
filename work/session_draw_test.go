package main

import "testing"

func TestSessionColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pre := hubSessionColor("Pre", dark)
		post := hubSessionColor("Post", dark)
		overnight := hubSessionColor("Overnight", dark)
		if pre != preColor.Alpha(0.07) {
			t.Errorf("Pre dark=%v = %v, want %v", dark, pre, preColor.Alpha(0.07))
		}
		if post != postColor.Alpha(0.07) {
			t.Errorf("Post dark=%v = %v, want %v", dark, post, postColor.Alpha(0.07))
		}
		if overnight != overnightColor.Alpha(0.07) {
			t.Errorf("Overnight dark=%v = %v, want %v", dark, overnight, overnightColor.Alpha(0.07))
		}
		if overnight == pre || overnight == post {
			t.Errorf("Overnight dark=%v = %v collides with Pre/Post", dark, overnight)
		}
		for _, session := range []string{"Intraday", "", "unknown"} {
			if c := hubSessionColor(session, dark); c.A != 0 {
				t.Errorf("%s dark=%v should have no shading", session, dark)
			}
		}
	}
}
