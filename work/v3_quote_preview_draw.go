package main

import (
	"time"
	"github.com/egoist/mygo/ui"
	"candle/market"
)

// Draw only an independent labeled range/last marker. No append, autoscale,
// hit-test mapping, candle replacement, volume, indicators or execution data.
func(a *application)drawV3QuotePreview(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32){
	if !a.v3SnapshotChart()||a.interval!="1m"||a.eth()||a.replay.active||a.replay.picking||a.err!=""||a.loading||len(bars)==0{return}
	if a.set.Chart.Type=="renko"||a.set.Chart.Type=="heikin"||a.set.Chart.Type=="heikin-ashi"{return}
	if a.share==nil||a.share.v3QuoteBasis==nil||a.feeds[a.share.key]!=a.share{return}
	symbol,e:=v3ChartSymbol(a.symbol);if e!=nil||symbol!=a.v3QuotePreview.Symbol{return}
	if !a.useV3Hub(a.symbol){return}
	v,ok:=a.share.v3QuoteBasis.Project(a.v3QuotePreview,time.Now())
	if !ok{return}
	last:=bars[len(bars)-1].T
	i:=len(bars)-1
	if v.Minute==last+60000{i++}else if v.Minute!=last{return}
	xx:=x(i)
	if xx<r.X+8||xx>r.X+r.W-8{return}
	top,bot,at:=y(v.High),y(v.Low),y(v.Last)
	// Avoid silently clipping an out-of-scale range or changing the scale.
	if top<r.Y||bot>r.Y+r.H||at<r.Y||at>r.Y+r.H{return}
	col:=k.amber
	p.Line(xx,top,xx,bot,2,col)
	p.Line(xx-4,at,xx+4,at,2,col)
	label(p,xx,min(r.Y+r.H-10,max(r.Y+10,top-10)),span("Quote sample",10,col,600),alignCenter)
}
