package main

import (
	"math"
	"sort"

	"candle/market"
)

const marketVendorClosedLimit=2048

// UI-thread only, scoped to one chart source generation. Fresh closed
// snapshots outrank subsequent local aggregation, not future vendor repairs.
type marketVendorClosed struct{
	rows map[int64]market.Bar
	rejected map[int64]market.Bar
}

func validVendorClosed(b market.Bar)bool{
	if b.T<=0||b.O<=0||b.C<=0||b.L<=0||b.L>min(b.O,b.C)||b.H<max(b.O,b.C)||b.V<0{return false}
	for _,v:=range []float64{b.O,b.H,b.L,b.C,b.V}{if math.IsNaN(v)||math.IsInf(v,0){return false}}
	return true
}

func(v *marketVendorClosed)verify(rows []market.Bar,requestedAt,period int64){
	if period<=0{return}
	for _,b:=range rows{
		if b.T>requestedAt-period-15_000||!validVendorClosed(b){continue}
		if v.rows==nil{v.rows=make(map[int64]market.Bar)}
		v.rows[b.T]=b
	}
	v.trim()
}

// Corrections from Hub's explicit closed vendor repair path can supersede a
// sealed row, but a normal Bar frame cannot.
func(v *marketVendorClosed)correct(rows []market.Bar){
	for _,b:=range rows{
		if !validVendorClosed(b){continue}
		if v.rows==nil{v.rows=make(map[int64]market.Bar)}
		v.rows[b.T]=b
	}
	v.trim()
}

func(v *marketVendorClosed)check(b market.Bar)(sealed,conflict bool){
	previous,ok:=v.rows[b.T]
	if !ok{return false,false}
	if previous==b{return true,false}
	// Repeated identical stale frames should not move the verification
	// watermark indefinitely and starve a fresh response.
	if old,ok:=v.rejected[b.T];ok&&old==b{return true,false}
	if v.rejected==nil{v.rejected=make(map[int64]market.Bar)}
	v.rejected[b.T]=b
	return true,true
}

func(v *marketVendorClosed)trim(){
	if len(v.rows)<=marketVendorClosedLimit{return}
	keys:=make([]int64,0,len(v.rows))
	for t:=range v.rows{keys=append(keys,t)}
	sort.Slice(keys,func(i,j int)bool{return keys[i]<keys[j]})
	for _,t:=range keys[:len(keys)-marketVendorClosedLimit]{delete(v.rows,t);delete(v.rejected,t)}
}
