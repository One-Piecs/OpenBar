package main

import "testing"

func TestSessionColors(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, session := range []string{"Pre", "Post", "Overnight"} {
			if c := sessionColor(session, dark); c.A <= 0 {
				t.Errorf("%s dark=%v has no color", session, dark)
			}
		}
		for _, session := range []string{"Intraday", "", "unknown"} {
			if c := sessionColor(session, dark); c.A != 0 {
				t.Errorf("%s dark=%v should have no shading", session, dark)
			}
		}
	}
}
