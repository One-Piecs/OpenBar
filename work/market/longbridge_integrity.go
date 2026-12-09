package market

import "slices"

// CandleIntegrityNotice names exact uncertain bucket times in milliseconds.
// Unknown is sticky: an incomplete range cannot be proved by one recent page.
type CandleIntegrityNotice struct {
	Times []int64
	Unknown bool
}

func hubIntegrityNotice(pending []int64,overflow bool,repaired []hubCandle,from,to,nowMs int64)CandleIntegrityNotice{
	n:=CandleIntegrityNotice{Unknown:overflow}
	add:=func(t int64){
		if t<=0 || t>nowMs/1000 || len(n.Times)>=2048 {n.Unknown=true;return}
		n.Times=append(n.Times,t*1000)
	}
	for _,t:=range pending {add(t)}
	for _,c:=range repaired {add(c.Time)}
	// Older Hub notices had only a range. A single bucket is exact;
	// multiple endpoints do not prove which internal rows were missing.
	if len(pending)==0 && len(repaired)==0 {
		if from==to && from>0 {add(from)} else {n.Unknown=true}
	}
	slices.Sort(n.Times)
	n.Times=slices.Compact(n.Times)
	return n
}
