package market

import (
	"math"
	"sort"

)

const VendorClosedLimit=2048

// UI-thread only, scoped to one chart source generation. Fresh closed
// snapshots outrank subsequent local aggregation, not future vendor repairs.
type VendorClosed struct{
	rows map[int64]Bar
	rejected map[int64]Bar
}

func ValidVendorClosed(b Bar)bool{
	if b.T<=0||b.O<=0||b.C<=0||b.L<=0||b.L>min(b.O,b.C)||b.H<max(b.O,b.C)||b.V<0{return false}
	for _,v:=range []float64{b.O,b.H,b.L,b.C,b.V}{if math.IsNaN(v)||math.IsInf(v,0){return false}}
	return true
}

func(v *VendorClosed)Verify(rows []Bar,requestedAt,period int64){
	if period<=0{return}
	for _,b:=range rows{
		if b.T>requestedAt-period-15_000||!ValidVendorClosed(b){continue}
		if v.rows==nil{v.rows=make(map[int64]Bar)}
		v.rows[b.T]=b
	}
	v.trim()
}

// Corrections from Hub's explicit closed vendor repair path can supersede a
// sealed row, but a normal Bar frame cannot.
func(v *VendorClosed)Correct(rows []Bar){
	for _,b:=range rows{
		if !ValidVendorClosed(b){continue}
		if v.rows==nil{v.rows=make(map[int64]Bar)}
		v.rows[b.T]=b
	}
	v.trim()
}

func(v *VendorClosed)Check(b Bar)(sealed,conflict bool){
	previous,ok:=v.rows[b.T]
	if !ok{return false,false}
	if previous==b{return true,false}
	// Repeated identical stale frames should not move the verification
	// watermark indefinitely and starve a fresh response.
	if old,ok:=v.rejected[b.T];ok&&old==b{return true,false}
	if v.rejected==nil{v.rejected=make(map[int64]Bar)}
	v.rejected[b.T]=b
	return true,true
}

func(v *VendorClosed)trim(){
	if len(v.rows)<=VendorClosedLimit{return}
	keys:=make([]int64,0,len(v.rows))
	for t:=range v.rows{keys=append(keys,t)}
	sort.Slice(keys,func(i,j int)bool{return keys[i]<keys[j]})
	for _,t:=range keys[:len(keys)-VendorClosedLimit]{delete(v.rows,t);delete(v.rejected,t)}
}

// Count is the retained sealed-row count; the fence is UI-thread owned.
func (v *VendorClosed) Count() int { return len(v.rows) }

// MatchesSealed reports whether this exact row is in the existing verified
// fence. UI-thread only, read-only: unlike Check it never records a rejection.
// A timestamp match alone does not prove the current OHLCV is authoritative.
func (v *VendorClosed) MatchesSealed(b Bar) bool {
	row, ok := v.rows[b.T]
	return ok && row == b
}
