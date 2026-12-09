package main

import (
	"time"

	"candle/market"
)

type marketChartFrame struct{
	bars []market.Bar
	brick float64
	provisional bool
}

// chartDisplayBars is the single visual OHLCV sequence. displayBars retains
// the upstream canonical/transform contract for analysis and order signals.
func(a *application)chartDisplayBars()([]market.Bar,float64,bool){
	if f:=a.chartFrame;f!=nil{return f.bars,f.brick,f.provisional}
	return a.chartDisplayBarsAt(time.Now().UnixMilli()+a.clock)
}
func(a *application)chartDisplayBarsAt(now int64)([]market.Bar,float64,bool){
	bars,brick:=a.displayBars()
	visual,provisional:=a.marketPreviewBars(bars,now)
	return visual,brick,provisional
}

// At the live edge, an adjacent provisional bucket advances the viewport
// exactly like a real appended bar. When looking back, preserve the
// canonical right-edge time. No fixed right-margin requirement.
func(a *application)chartDisplayView(n int,w float32)view{
	v:=a.view
	base,_:=a.displayBars()
	if extra:=n-len(base);extra>0&&v.offset<0{v.offset-=float32(extra)}
	a.clampView(&v,w,n)
	return v
}
