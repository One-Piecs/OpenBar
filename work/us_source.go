package main

import "candle/market"

var usSourceOptions = []option{
	{string(market.USAuto), "自动"},
	{string(market.USSina), "新浪财经"},
}

// sinaServes is whether sym's bars and prices come straight from Sina: a US
// stock, with Sina picked in the settings.
func (a *application) sinaServes(sym string) bool {
	return a.usSource == market.USSina && market.IsUSStock(sym)
}

func (a *application) applyUSSource(source market.USSource) {
	a.set.USSource = source.Normalized()
	if a.usSource == a.set.USSource {
		return
	}
	a.usSource = a.set.USSource
	a.reloadMarkets(market.IsUSStock)
}
