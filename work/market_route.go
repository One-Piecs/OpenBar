package main

import (
	"context"

	"candle/market"
)

// preferredMarketFeed decorates the configured upstream feed, never replaces
// its session or adjustment options. Both quote and chart routing use it.
func (a *application) preferredMarketFeed(sym string, original market.Feed, chart bool) market.Feed {
	if a.set.HubOff || a.sinaServes(sym) || !market.HubSupportsSymbol(sym) {
		return original
	}
	// The Hub does not support backward adjustment. Use the configured
	// A-share source when explicitly selected.
	if market.IsAShare(sym) && a.east.AShareSource.Normalized() != market.AShareAuto ||
		chart && market.IsEastmoney(sym) && a.set.Adjustment == market.AdjustmentBackward {
		return original
	}
	lb := market.NewLongbridgeWithResolver(original, a.hubResolver)
	if chart {
		if market.IsUSStock(sym) {
			lb.Session = "intraday"
			if a.set.StocksETH {
				lb.Session = "all"
			}
		} else if market.IsEastmoney(sym) {
			lb.Adjust = "forward"
			if a.set.Adjustment == market.AdjustmentNone {
				lb.Adjust = "none"
			}
		}
	}
	return lb
}

// marketHistoryPage pins pagination to the applied provider generation.
// For ordinary feeds and unseeded primary charts, keep the original path.
func marketHistoryPage(ctx context.Context, feed market.Feed, symbol, interval string, end int64, limit int, epoch *marketSourceEpoch, store chartKlineStore) ([]market.Bar, error) {
	interval = intradayOf(interval)
	if chart, ok := feed.(market.ChartFeed); ok && epoch != nil {
		chart = chart.WithChartVendorOHLCV(epoch.vendorOHLCV)
		if store != nil {
			if id, valid := chartSQLiteIdentity(feed, symbol, interval, epoch.source); valid {
				if got, err := store.readBefore(ctx, id, end+1, limit, true); err == nil && len(got) >= limit {
					return got, nil
				}
			}
		}
		got, err := chart.ChartKlinesAt(epoch.endpoint.Context(ctx), symbol, interval, end, limit, epoch.source)
		if err == nil && store != nil && len(got) > 0 {
			if id, valid := chartSQLiteIdentity(feed, symbol, interval, epoch.source); valid {
				_ = store.upsert(ctx, id, got, cacheVerified, got[0].T, end)
			}
		}
		return got, err
	}
	return feed.Klines(ctx, symbol, interval, end, limit)
}

// marketAnalysisAdjustment is shared by Chan and Wave. Preserve the
// existing injected-wave-feed behavior for offline tests.
func marketAnalysisAdjustment(a *application,symbol,interval string)string{
	if a!=nil && a.waveFeed==nil {
		if lb,ok:=a.barFeed(symbol).(market.ChartFeed);ok {
			return lb.ChartAdjustment(symbol, interval)
		}
	}
	switch {
	case market.IsUSStock(symbol) && a.set.HubOff:
		return "split"
	case market.IsEastmoney(symbol):
		switch a.priceAdjustment(symbol, interval) {
		case market.AdjustmentNone:
			return "none"
		case market.AdjustmentBackward:
			return "backward"
		}
		return "forward"
	case market.IsUSStock(symbol):
		return "forward"
	default:
		return "none"
	}
}


// A known fallback or an in-flight source transition cannot establish
// the primary chart's corporate-action basis for full Wave evaluation.
func(a *application)waveHubSourceBlocked(symbol string)bool{
	return a.waveHubSourceBlockReason(symbol)!=""
}
func(a *application)waveHubSourceBlockReason(symbol string)string{
	if a.waveFeed!=nil{return ""}
	if _,ok:=a.barFeed(symbol).(market.ChartFeed);!ok{return ""}
	if a.symbol==symbol&&a.cell!=nil&&a.cell.share!=nil{
		next:=a.cell.share.marketSource.Load()
		if next!=nil&&next!=a.cell.marketSource{return "行情源切换尚未完成"}
	}
	epoch:=a.waveAppliedEpoch(symbol,a.interval)
	if epoch==nil{return ""}
	if epoch.source!=market.ChartHub{return "主图正在使用备用行情源"}
	if !epoch.endpointCurrent(){return "Hub 连接正在重新同步"}
	return ""
}

func(a *application)waveAppliedEpoch(symbol,interval string)*marketSourceEpoch{
	if a.symbol==symbol&&a.interval==interval&&a.cell!=nil&&a.cell.marketSource!=nil{
		return a.cell.marketSource
	}
	if f:=a.feeds[a.feedKey(symbol,interval)];f!=nil{
		for _,c:=range f.cells{if c!=nil&&c.marketSource!=nil{return c.marketSource}}
	}
	return nil
}

func(a *application)waveAppliedSource(symbol,interval string)(market.ChartSource,bool){
	if e:=a.waveAppliedEpoch(symbol,interval);e!=nil{return e.source,true}
	return 0,false
}

