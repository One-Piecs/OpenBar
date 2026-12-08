package research

import (
	"math"
	"testing"
)

func TestIndependentComparison(t *testing.T) {
	a := Leg{Point{10, 4}, Point{20, 6}}
	b := Leg{Point{15, 7}, Point{30, 9}}
	v := Compare(&a, &b)
	if v.Relation != "aligned" || *v.Code != 1 || *v.Chan.Leg != a || *v.Wave.Leg != b {
		t.Fatal(v)
	}
	v.Chan.Leg.To.Price = 100
	if a.To.Price != 6 {
		t.Fatal("input mutated")
	}
	b.To.Price = 5
	if v = Compare(&a, &b); v.Relation != "opposed" || *v.Code != -1 {
		t.Fatal(v)
	}
	b.To.Price = 7
	if v = Compare(&a, &b); v.Relation != "flat" || *v.Code != 0 {
		t.Fatal(v)
	}
	if v = Compare(&a, nil); v.Code != nil || v.Wave.Status != "missing" || v.Chan.Direction == nil {
		t.Fatal(v)
	}
	for _, bad := range []Leg{{Point{10, 4}, Point{10, 5}}, {Point{20, 4}, Point{10, 5}}, {Point{10, 4}, Point{20, math.NaN()}}, {Point{10, 4}, Point{20, math.Inf(1)}}, {Point{10, 4}, Point{20, 0}}} {
		if v = Compare(&a, &bad); v.Code != nil || v.Wave.Status != "invalid_geometry" || v.Wave.Leg != nil {
			t.Fatal(v)
		}
	}
}
