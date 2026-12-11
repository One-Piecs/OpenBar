package main

import (
	"fmt"
	"time"
	"strings"

	"candle/market"
	"candle/lang"
)

// marketSourceTooltip is intentionally limited to the provider and selected
// route. Detailed data quality evidence is available via the chart menu.
func(a *application)marketSourceTooltip()string{
	name:=a.marketSourceLabel(true)
	if name==""{return ""}
	return lang.T("行情源")+": "+name
}

func(a *application)marketSourceLabel(includeRoute bool)string{
	if a.share==nil{return ""}
	e:=a.share.marketSource.Load()
	name:=""
	if e==nil{
		if market.IsYahoo(a.symbol){name="Yahoo Finance"}
		if market.IsEastmoney(a.symbol){name=lang.T("东方财富")+" / "+lang.T("腾讯")}
	}else{
		if a.cell.marketSource!=e||!e.endpointCurrent(){return lang.T("行情源切换中")}
		switch e.source{
		case market.ChartHub:
			name="Longbridge Hub"
			route:=""
			switch a.hubResolver.SelectedSource(){
			case market.LongbridgeSourceLocal:route=lang.T("本地服务")
			case market.LongbridgeSourceManual:route=lang.T("手工配置")
			case market.LongbridgeSourceEmbedded:route=lang.T("内嵌服务")
			}
			if includeRoute&&route!=""{name+=" ("+route+")"}
		case market.ChartFallback:
			name=lang.T("备用行情")
			if market.IsYahoo(a.symbol){name="Yahoo Finance"}else if market.IsEastmoney(a.symbol){name=lang.T("东方财富")}
		case market.ChartSecondary:
			name=lang.T("备用行情")
			if market.IsEastmoney(a.symbol){name=lang.T("腾讯")}
		}
	}
	return name
}

func(a *application)marketDataDiagnostic()string{
	if a.share==nil{return ""}
	e:=a.share.marketSource.Load()
	if e==nil{
		if market.IsYahoo(a.symbol){return lang.T("行情源")+": Yahoo Finance"}
		if market.IsEastmoney(a.symbol){return lang.T("行情源")+": "+lang.T("东方财富")+" / "+lang.T("腾讯")}
		return ""
	}
	if a.cell.marketSource!=e||!e.endpointCurrent(){return lang.T("行情源切换中")}
	session:="RTH"
	if a.eth(){session="ETH"}
	parts:=[]string{a.symbol+" "+a.interval+" "+session}
	switch e.source{
	case market.ChartHub:
		parts=append(parts,lang.T("行情源")+": Longbridge Hub")
		switch a.hubResolver.SelectedSource(){
		case market.LongbridgeSourceLocal:parts=append(parts,lang.T("当前路由")+": "+lang.T("本地服务"))
		case market.LongbridgeSourceManual:parts=append(parts,lang.T("当前路由")+": "+lang.T("手工配置"))
		case market.LongbridgeSourceEmbedded:parts=append(parts,lang.T("当前路由")+": OAuth "+lang.T("内嵌服务"))
		}
	case market.ChartFallback:
		name:=lang.T("备用行情")
		if market.IsYahoo(a.symbol){name="Yahoo Finance"}else if market.IsEastmoney(a.symbol){name=lang.T("东方财富")}
		parts=append(parts,lang.T("行情源")+": "+name)
	case market.ChartSecondary:
		name:=lang.T("备用行情")
		if market.IsEastmoney(a.symbol){name=lang.T("腾讯")}
		parts=append(parts,lang.T("行情源")+": "+name)
	}
	if e.vendorOHLCV{
		parts=append(parts,lang.T("K线更新")+": "+lang.T("权威K线轮询")+" + "+lang.T("Hub 暂定蜡烛推送"))
		if e.vendorSeedPending.Load(){parts=append(parts,lang.T("缓存待校验"))}
		if e.vendorStale(time.Now().UnixMilli()){parts=append(parts,lang.T("权威K线待更新"))}
		if b:=e.vendorTail;b.T>0{
			parts=append(parts,fmt.Sprintf("Vendor %s %s O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",time.UnixMilli(b.T).UTC().Format("2006-01-02 15:04:05 UTC"),b.Session,b.O,b.H,b.L,b.C,b.V))
		}
		if e.lastVendorAt>0{parts=append(parts,"Received "+time.UnixMilli(e.lastVendorAt).UTC().Format("15:04:05 UTC"))}
		if e.vendorQuoteAt>0{parts=append(parts,"Quote "+time.UnixMilli(e.vendorQuoteAt).UTC().Format("15:04:05 UTC"))}
		if e.vendorLagging(time.Now().UnixMilli()){parts=append(parts,"Quote ahead of vendor candle; not verified current")}
		if m:=e.vendorPaint;m.passes>0{
			parts=append(parts,fmt.Sprintf("Painter last=%s duration=%dms passes=%d displayed close=%.8g provisional=%t",time.UnixMilli(m.lastPass).UTC().Format("15:04:05.000 UTC"),m.passMs,m.passes,m.lastClose,m.provisional))
		}
		if m:=e.vendorPaint;m.samples>0{
			parts=append(parts,fmt.Sprintf("Receipt-to-painter last=%dms max=%dms samples=%d (not screen-present latency)",m.last,m.max,m.samples))
		}
	}else if e.source==market.ChartHub{
		mode:=lang.T("Hub K线推送")
		if a.marketPollingCandles(time.Now().UnixMilli()){mode=lang.T("已连接，轮询更新")}
		parts=append(parts,lang.T("K线更新")+": "+mode)
	}
	if bars:=a.live();len(bars)>0{
		b:=bars[len(bars)-1]
		parts=append(parts,fmt.Sprintf("Chart %s %s O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",time.UnixMilli(b.T).UTC().Format("2006-01-02 15:04:05 UTC"),b.Session,b.O,b.H,b.L,b.C,b.V))
		if e.vendorOHLCV{
			q:=a.quotes[a.symbol]
			if q.Last>0{
				parts=append(parts,fmt.Sprintf("Quote last=%.8g / Candle close=%.8g",q.Last,b.C))
				if q.ExchangeTime>0{parts=append(parts,fmt.Sprintf("Quote event=%s %s",time.UnixMilli(q.ExchangeTime).UTC().Format("15:04:05.000 UTC"),q.HubSession))}
			}
			if p:=a.share.pricePreview.Load();p!=nil{
				parts=append(parts,fmt.Sprintf("Hub price preview %.8g %s event=%s bucket=%s",p.Price,p.Session,time.UnixMilli(p.At).UTC().Format("15:04:05.000 UTC"),time.UnixMilli(p.T).UTC().Format("15:04:05 UTC")))
			}
			p:=e.vendorForming.Load()
			now:=time.Now().UnixMilli()
			_,_,reason:=marketVendorVisualBars(bars,p,a.share.closedThrough,e.vendorTailChangedAt,a.intervalMs(),now+a.clock,market.IsUSStock(a.symbol)&&a.eth())
			if a.replay.active||a.replay.picking||a.set.Chart.Type=="renko"||a.set.Chart.Type=="heikin"{reason="DISPLAY_MODE"}
			if reason==""{reason="ELIGIBLE"}
			parts=append(parts,"Hub forming: "+reason)
			if p!=nil{
				r:=p.Bar
				parts=append(parts,fmt.Sprintf("Hub frame %s %s O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",time.UnixMilli(r.T).UTC().Format("2006-01-02 15:04:05 UTC"),r.Session,r.O,r.H,r.L,r.C,r.V))
				parts=append(parts,fmt.Sprintf("Hub receipt age=%dms; retained frames=%d; vendor request cut=%s",now-p.At,len(p.Previous)+1,time.UnixMilli(e.vendorTailChangedAt).UTC().Format("15:04:05.000 UTC")))
			}
		}
		if visual,_,ok:=a.chartDisplayBars();ok{
			p:=visual[len(visual)-1]
			parts=append(parts,fmt.Sprintf("~ O=%.8g H=%.8g L=%.8g C=%.8g V=%.8g",p.O,p.H,p.L,p.C,p.V))
		}
	}
	if reason:=a.share.marketDiagnostic.Load();reason!=nil&&*reason!=""{parts=append(parts,*reason)}
	return strings.Join(parts,"\n")
}
