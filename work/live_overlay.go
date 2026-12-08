package main

import (
	"math"

	"candle/market"
	"github.com/egoist/mygo/ui"
)

// Shared display contract, not a Feed or Bar interface. Provider-specific
// validation (scope, source, adjustment, epoch, freshness) remains separate.
// No transformed chart, replay, stale/detached feed or missing history may
// receive a raw sample overlay.
func(a *application) liveOverlayAllowed(bars []market.Bar)bool{
	f:=a.share
	return f!=nil&&f.ctx!=nil&&f.ctx.Err()==nil&&a.feeds[f.key]==f&&
		a.interval=="1m"&&!a.eth()&&!a.loading&&a.err==""&&!a.replay.active&&!a.replay.picking&&
		(a.set.Chart.Type==""||a.set.Chart.Type=="hollow")&&len(bars)>0
}
func liveOverlayIndex(bars []market.Bar,minute int64,allowSame bool)(int,bool){
	if len(bars)==0||minute<=0||minute%60000!=0{return 0,false}
	i:=len(bars)-1
	last:=bars[i].T
	if minute==last+60000{return i+1,true}
	if allowSame&&minute==last{return i,true}
	return 0,false
}
func validLivePriceRange(first,high,low,last float64)bool{
	for _,v:=range []float64{first,high,low,last}{
		if v<=0||math.IsNaN(v)||math.IsInf(v,0){return false}
	}
	return high>=max(first,last)&&low<=min(first,last)
}
func finiteDisplayCoord(v float32)bool{return !math.IsNaN(float64(v))&&!math.IsInf(float64(v),0)}

// The sampled price range is drawn separately, offset from an existing
// candle. Do not extrapolate the scale or paint partly clipped extrema.
func drawLiveSampleRange(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,i int,x func(int)float32,y func(float64)float32,first,high,low,last float64,caption string){
	if !validLivePriceRange(first,high,low,last){return}
	xx:=x(i)
	if i==len(bars)-1{xx+=5}
	top,bot,at:=y(high),y(low),y(last)
	if !finiteDisplayCoord(xx)||!finiteDisplayCoord(top)||!finiteDisplayCoord(bot)||!finiteDisplayCoord(at)||top>at||at>bot||xx-4<r.X||xx+4>r.X+r.W||top<r.Y+10||bot>r.Y+r.H-10{return}
	p.Line(xx,top,xx,bot,1,k.amber)
	p.Line(xx-4,at,xx+4,at,2,k.amber)
	label(p,xx,max(r.Y+10,top-10),span(caption,10,k.amber,600),alignCenter)
}
