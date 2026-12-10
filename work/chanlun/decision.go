package chanlun

// PlanDecision is presentation-only. Existing triggered plans are not
// cancelled or rewritten when the structural bias changes.
type PlanDecision struct {
	State, Direction, BiasDirection string
	Priority [2]string
}

// CoordinatePlans follows trend-workbench's 60/40 structural band and
// triggered-plan precedence. Plan slots remain long, short.
func CoordinatePlans(plans [2]Plan, bias Bias) PlanDecision {
	d := PlanDecision{State:"unavailable", Direction:"neutral", BiasDirection:"neutral", Priority:[2]string{"balanced","balanced"}}
	switch {
	case bias.Long>=60: d.BiasDirection="long"
	case bias.Long<=40: d.BiasDirection="short"
	}
	var active, triggered int
	activeSide, triggeredSide := -1,-1
	for i,p:=range plans {
		if p.Status=="waiting"||p.Status=="triggered" {
			active++; activeSide=i
		}
		if p.Status=="triggered" {
			triggered++; triggeredSide=i
		}
	}
	side:=func(i int)string{if i==0{return "long"};return "short"}
	switch {
	case active==0:
	case triggered>1:
		d.State="conflict"
	case triggered==1:
		d.State,d.Direction="tracking",side(triggeredSide)
	default:
		d.State="waiting"
		if active==1 {d.Direction=side(activeSide)} else {d.Direction=d.BiasDirection}
	}
	if d.Direction!="neutral" {
		for i:=range d.Priority {
			d.Priority[i]="alternative"
			if side(i)==d.Direction {d.Priority[i]="primary"}
		}
	}
	return d
}
