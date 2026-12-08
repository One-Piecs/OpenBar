package main

import (
	"time"
	"github.com/egoist/mygo/ui"
	"candle/market"
)

// Draw only an independent labeled range/last marker. No append, autoscale,
// hit-test mapping, candle replacement, volume, indicators or execution data.
func(a *application)drawV3QuotePreview(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32){
	if !a.v3SnapshotChart()||!a.liveOverlayAllowed(bars){return}
	if a.share==nil||a.share.v3QuoteBasis==nil||a.feeds[a.share.key]!=a.share{return}
	preview:=a.quotePreviewFor(a.symbol)
	symbol,e:=v3ChartSymbol(a.symbol);if e!=nil||symbol!=preview.Symbol{return}
	if !a.useV3Hub(a.symbol){return}
	v,ok:=a.share.v3QuoteBasis.Project(preview,time.Now())
	if !ok{return}
	i,ok:=liveOverlayIndex(bars,v.Minute,true)
	if !ok{return}
	drawLiveSampleRange(p,r,k,bars,i,x,y,v.First,v.High,v.Low,v.Last,"Quote sample")
}
