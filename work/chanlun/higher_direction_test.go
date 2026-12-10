package chanlun

import "testing"

func TestHigherDirectionReferenceBoundary(t *testing.T) {
	for _, tc := range []struct {
		factors [4]int
		want int
	}{
		{[4]int{-18, 12, 7, 10}, 0},
		{[4]int{0, -12, 7, 10}, 0},
		{[4]int{18, -12, 0, 10}, 0},
		{[4]int{-18, 12, 0, -10}, 0},
		{[4]int{0, 0, 7, -10}, 1},
		{[4]int{0, 0, -7, 10}, -1},
		{[4]int{0, 0, 0, 10}, 0},
		{[4]int{18, 12, 7, -10}, 1},
		{[4]int{-18, -12, -7, 10}, -1},
	} {
		if got := HigherDirection(Bias{Factors: tc.factors}); got != tc.want {
			t.Errorf("factors %v: %d != %d", tc.factors, got, tc.want)
		}
	}
}
