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
func (a *application) marketSourceTooltip() string {
	name := a.marketSourceLabel(true)
	switch name {
	case "", lang.T("行情源待确认"), lang.T("行情源切换中"):
		return name
	default:
		return lang.T("行情源") + ": " + name
	}
}

func (a *application) marketSourceLabel(includeRoute bool) string {
	if a.share == nil {
		return ""
	}
	e := a.share.marketSource.Load()
	if e == nil {
		if !market.IsYahoo(a.symbol) && !market.IsEastmoney(a.symbol) {
			return ""
		}
		switch feed := a.barFeedOf(a.symbol).(type) {
		case market.ChartFeed:
			return lang.T("行情源待确认")
		case market.Yahoo:
			return "Yahoo Finance"
		case market.Eastmoney:
			if market.IsAShare(a.symbol) {
				return lang.T(feed.AShareSource.Label())
			}
			return lang.T("自动")
		}
		return ""
	}
	if a.cell.marketSource != e || !e.endpointCurrent() {
		return lang.T("行情源切换中")
	}
	return a.appliedMarketSourceLabel(e, includeRoute)
}

func (a *application) appliedMarketSourceLabel(e *marketSourceEpoch, includeRoute bool) string {
	switch e.source {
	case market.ChartHub:
		if includeRoute {
			switch a.hubResolver.SelectedSource() {
			case market.LongbridgeSourceLocal:
				return "Longbridge Hub (" + lang.T("本地服务") + ")"
			case market.LongbridgeSourceManual:
				return "Longbridge Hub (" + lang.T("手工配置") + ")"
			case market.LongbridgeSourceEmbedded:
				return "Longbridge Hub (" + lang.T("内嵌服务") + ")"
			}
		}
		return "Longbridge Hub"
	case market.ChartTDX:
		return lang.T("通达信")
	case market.ChartFallback:
		switch {
		case market.IsYahoo(a.symbol):
			return "Yahoo Finance"
		case market.IsEastmoney(a.symbol):
			return lang.T("东方财富")
		}
	case market.ChartSecondary:
		if market.IsEastmoney(a.symbol) {
			return lang.T("腾讯")
		}
		if market.IsYahoo(a.symbol) {
			if backup, ok := a.yahoo.Backup.(interface{ Provider(string) string }); ok {
				if provider := backup.Provider(a.symbol); provider != "" {
					return lang.T(provider)
				}
			}
		}
	}
	return lang.T("备用行情")
}

func(a *application)marketDataDiagnostic()string{
	if a.share==nil{return ""}
	e:=a.share.marketSource.Load()
	if e==nil{
		return a.marketSourceTooltip()
	}
	if a.cell.marketSource!=e||!e.endpointCurrent(){return lang.T("行情源切换中")}
	session:="RTH"
	if a.eth(){session="ETH"}
	parts:=[]string{a.symbol+" "+a.interval+" "+session, lang.T("行情源")+": "+a.appliedMarketSourceLabel(e, false)}
	if e.source == market.ChartHub {
		switch a.hubResolver.SelectedSource(){
		case market.LongbridgeSourceLocal:parts=append(parts,lang.T("当前路由")+": "+lang.T("本地服务"))
		case market.LongbridgeSourceManual:parts=append(parts,lang.T("当前路由")+": "+lang.T("手工配置"))
		case market.LongbridgeSourceEmbedded:parts=append(parts,lang.T("当前路由")+": OAuth "+lang.T("内嵌服务"))
		}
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
