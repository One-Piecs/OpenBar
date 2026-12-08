// Package research compares independent retrospective geometry without
// aligning endpoints or interpreting it as a trading signal.
package research

import "math"

type Point struct {
	OpenAt int64   `json:"open_at"`
	Price  float64 `json:"price"`
}
type Leg struct {
	From Point `json:"from"`
	To   Point `json:"to"`
}
type Component struct {
	Status    string `json:"status"`
	Leg       *Leg   `json:"leg"`
	Direction *int   `json:"direction"`
}
type Comparison struct {
	Chan     Component `json:"chan"`
	Wave     Component `json:"wave"`
	Relation string    `json:"relation"`
	Code     *int      `json:"code"`
}

func component(l *Leg) Component {
	if l == nil {
		return Component{Status: "missing"}
	}
	valid := func(p Point) bool { return p.OpenAt > 0 && p.Price > 0 && !math.IsInf(p.Price, 0) }
	if !valid(l.From) || !valid(l.To) || l.To.OpenAt <= l.From.OpenAt {
		return Component{Status: "invalid_geometry"}
	}
	copy := *l
	d := 0
	status := "flat"
	if l.To.Price > l.From.Price {
		d, status = 1, "directional"
	} else if l.To.Price < l.From.Price {
		d, status = -1, "directional"
	}
	return Component{Status: status, Leg: &copy, Direction: &d}
}

// Compare preserves the two independently selected latest legs, including
// their distinct endpoint times. No missing component is inferred from the
// other. Code is +1 aligned, -1 opposed, 0 flat, nil unavailable.
func Compare(chanLeg, waveLeg *Leg) Comparison {
	c := Comparison{Chan: component(chanLeg), Wave: component(waveLeg), Relation: "unavailable"}
	if c.Chan.Direction == nil || c.Wave.Direction == nil {
		return c
	}
	a, b := *c.Chan.Direction, *c.Wave.Direction
	code := a * b
	c.Code = &code
	switch code {
	case 1:
		c.Relation = "aligned"
	case -1:
		c.Relation = "opposed"
	default:
		c.Relation = "flat"
	}
	return c
}
