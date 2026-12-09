package market

import (
	"math"
	"strings"
)

// Validate the repaired row at the wire boundary; only raw, closed rows
// from the requested session are eligible for the historical callback.
func hubRepairBar(c hubCandle,in Instrument,interval,session string,from,to,nowMs int64)(Bar,bool){
	iv,ok:=ParseInterval(interval)
	if !ok || !iv.Intraday() || c.Time<from || c.Time>to || c.Revision<=0 ||
		c.Quality!="CONFIRMED" || c.Time*1000+iv.Ms()>nowMs || c.Volume<0 {
		return Bar{},false
	}
	switch strings.ToLower(c.Session){
	case "intraday":
	case "pre","post","overnight":
		if session!="all" {return Bar{},false}
	default:return Bar{},false
	}
	for _,v:=range []float64{c.Open,c.High,c.Low,c.Close,c.Volume}{
		if math.IsNaN(v)||math.IsInf(v,0){return Bar{},false}
	}
	if c.Open<=0 || c.Close<=0 || c.Low<=0 || c.Low>min(c.Open,c.Close) || c.High<max(c.Open,c.Close) {
		return Bar{},false
	}
	b:=c.bar(in,interval)
	if isUSClosedFlatBar(in.ID,interval,b){return Bar{},false}
	return b,true
}
