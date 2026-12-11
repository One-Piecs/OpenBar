package main

import (
	"time"

	"candle/market"
)

type marketChartFrame struct{
	bars []market.Bar
	brick float64
	provisional bool
	indicators map[int64]*series // painter-local visual calculation cache
}

type marketPaintLatency struct{
	receipt,painted,last,max int64
	samples uint64
	lastPass, passMs int64
	passes uint64
	lastClose float64
	provisional bool
}
func(m *marketPaintLatency)record(frame *marketVendorForming,drawn market.Bar,now int64){
	if frame==nil||frame.At<=m.receipt||frame.At>now||frame.Bar!=drawn{return}
	m.receipt,m.painted=frame.At,now
	m.last=now-frame.At
	m.max=max(m.max,m.last)
	m.samples++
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

// A bounded repaint watchdog is independent of whether the latest provisional
// observation passes the projection fence. Never poll a provider here; just
// sample the immutable mailbox again on an active chart at the live edge.
func (a *application) marketLiveRepaintNeeded(e *marketSourceEpoch, last market.Bar, now int64) bool {
	if e == nil || a.share == nil || a.share.marketSource.Load() != e ||
		a.cell.marketSource != e || !e.vendorOHLCV || !e.endpointCurrent() ||
		a.set.HubOff || a.replay.active || a.replay.picking ||
		a.set.Chart.Type == "renko" || a.set.Chart.Type == "heikin" ||
		a.intervalMs() >= 86_400_000 || a.intervalMs() <= 0 {
		return false
	}
	if marketVendorRecentlyActive(e.vendorActivity.Load(),now) { return true }
	// A current official candle can precede the first push after subscribe.
	// Use the local clock for the receive watchdog, not a foreign exchange
	// clock offset; a quiet/closed chart does not refresh indefinitely.
	return (a.stream == live || a.stream == subscribed) &&
		last.T <= now && now < last.T+a.intervalMs()
}
