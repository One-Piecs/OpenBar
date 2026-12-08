package main

import (
	"math"

	"github.com/egoist/mygo/ui"
	"candle/market"
)

// A deliberately noninteractive preview, with no live price, axis mapping,
// overlays, indicators or replay. The source is never assigned to cell.bars.
func drawV3StalePreview(p *ui.Painter,r ui.Rect,k palette,all []market.Bar){
	bars:=all[max(0,len(all)-120):]
	if len(bars)==0||r.W<40||r.H<40{return}
	lo,hi:=math.Inf(1),math.Inf(-1)
	for _,b:=range bars{
		if math.IsNaN(b.L)||math.IsNaN(b.H)||math.IsInf(b.L,0)||math.IsInf(b.H,0)||b.H<b.L{return}
		lo=min(lo,b.L);hi=max(hi,b.H)
	}
	if hi==lo{hi=lo+1}
	w,h:=r.W-24,r.H-24
	step:=w/float32(len(bars))
	y:=func(v float64)float32{return r.Y+12+h*float32(1-(v-lo)/(hi-lo))}
	col:=k.muted.Alpha(0.45)
	for i,b:=range bars{
		if math.IsNaN(b.O)||math.IsNaN(b.C)||math.IsInf(b.O,0)||math.IsInf(b.C,0)||b.O<b.L||b.O>b.H||b.C<b.L||b.C>b.H{continue}
		x:=r.X+12+(float32(i)+0.5)*step
		p.Line(x,y(b.H),x,y(b.L),1,col)
		top,bottom:=min(y(b.O),y(b.C)),max(y(b.O),y(b.C))
		bw:=max(float32(1),step*0.6)
		p.Fill(ui.Rect{X:x-bw/2,Y:top,W:bw,H:max(float32(1),bottom-top)},col,0)
	}
}
