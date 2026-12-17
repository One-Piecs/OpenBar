package pine

import (
	"os"
	"testing"
)

func TestShippedEMACrossAlertConditions(t *testing.T) {
	src, err := os.ReadFile("../indicators/strat_ma_cross.pine")
	if err != nil {
		t.Fatal(err)
	}
	script, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(script.Alerts) != 2 || script.Alerts[0].Title != "金叉" || script.Alerts[1].Title != "死叉" {
		t.Fatalf("alert conditions: %+v", script.Alerts)
	}
	for idx, cross := range []float64{200, 1} {
		prices := make([]float64, 40)
		for i := range prices {
			prices[i] = 100
		}
		last := len(prices) - 1
		prices[last] = cross
		bars := closes(prices...)
		for _, closed := range []bool{false, true} {
			got := script.Run(nil, bars, nil, 0, Env{LastClosed: closed})
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			for cond := range script.Alerts {
				want := 0.0
				if closed && cond == idx {
					want = 1
				}
				if v := got.AlertVals[cond][last]; v != want {
					t.Fatalf("cross %g, condition %d, closed=%v: got %g, want %g", cross, cond, closed, v, want)
				}
			}
		}
	}
}
