package main

import (
	"candle/chanlun"
	"candle/market"
)

type chanBias = chanlun.Bias

func assessChan(bars []market.Bar, chart chanChart) chanBias {
	return chanlun.Assess(bars, chart)
}
