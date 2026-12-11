package market

import (
	"math"
	"strings"
	"sync"
)

// Validate the repaired row at the wire boundary; only raw, closed rows
// from the requested session are eligible for the historical callback.
func hubRepairBar(c hubCandle,in Instrument,interval,session string,from,to,nowMs int64)(Bar,bool){
	iv,ok:=ParseInterval(interval)
	if !ok || !iv.Intraday() || c.Time<from || c.Time>to || c.Revision<=0 ||
		c.Ambiguous || c.Quality!="CONFIRMED" || c.Time*1000+iv.Ms()>nowMs || c.Volume<0 {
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

// The caller holds mu across the fence check and publication callback, so
// a compatibility bridge cannot publish an old row behind a correction.
type hubRepairFence struct {
	mu sync.Mutex
	rows map[int64]hubRepairRevision
}

type hubRepairRevision struct {
	revision int64
	repaired bool
}

const hubRepairFenceLimit=2048

func (f *hubRepairFence) sealed(t int64)bool{return f.rows[t].repaired}

func (f *hubRepairFence) live(t,revision int64)(accepted,overflow bool){
	if revision<0{return false,false}
	old:=f.rows[t]
	if old.revision>revision || (old.repaired && revision<=old.revision){return false,false}
	if revision==0{return true,false}
	return f.store(t,hubRepairRevision{revision:revision})
}

func (f *hubRepairFence) repair(t,revision int64)(accepted,overflow bool){
	old:=f.rows[t]
	if revision<=0 || revision<old.revision || (old.repaired && revision==old.revision){return false,false}
	return f.store(t,hubRepairRevision{revision:revision,repaired:true})
}

func (f *hubRepairFence) store(t int64,row hubRepairRevision)(bool,bool){
	if f.rows==nil{f.rows=make(map[int64]hubRepairRevision)}
	if _,ok:=f.rows[t];!ok && len(f.rows)>=hubRepairFenceLimit{return false,true}
	f.rows[t]=row
	return true,false
}
