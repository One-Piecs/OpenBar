package main

import (
	"testing"

	"candle/market"
)

func TestMarketQuoteEventWatermark(t *testing.T) {
	current := market.Ticker{Symbol: "US:AAPL", Last: 105.20, ExchangeTime: 1005}
	for _, tc := range []struct {
		name string
		quote market.Ticker
		accept bool
	}{
		{"older", market.Ticker{Last: 105.10, ExchangeTime: 1003}, false},
		{"newer", market.Ticker{Last: 105.30, ExchangeTime: 1006}, true},
		{"invalid", market.Ticker{Last: 0, ExchangeTime: 1006}, false},
		{"legacy", market.Ticker{Last: 105.30}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := marketQuoteAccepts(current, tc.quote); got != tc.accept {
				t.Fatalf("accept=%v want=%v", got, tc.accept)
			}
		})
	}
}
