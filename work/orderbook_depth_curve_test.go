package main

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/market"
)

func TestOrderBookSingleLevelDepthCurve(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			dark := theme == "dark"
			a := testApp()
			a.set.HubOff = false
			a.open("US:SOXL", "1h")
			a.toggleOrderBook()
			a.ob.Book = market.OrderBook{
				Symbol: "US:SOXL", UpdatedAt: 1,
				Bids: []market.DepthLevel{{Price: 43.36, Qty: 2820, Total: 2820}},
				Asks: []market.DepthLevel{{Price: 43.37, Qty: 2, Total: 2}},
			}
			a.ob.Loading = false
			a.ob.longbridge.depth.pushed = true
			tt := newTester(a, dark)
			shot(t, tt, "orderbook-single-level-"+theme)

			panel, panelOK := tt.Find("盘口深度")
			source, sourceOK := tt.Find("长桥盘口推送")
			if !panelOK || !sourceOK {
				t.Fatal("stock order book panel is missing")
			}
			left := ui.Rect{X: panel.X + 18, Y: source.Y + source.H, W: panel.W/2 - 24, H: 92}
			right := left
			right.X += panel.W / 2
			k := paletteFor(dark)
			bid := countPixels(tt.Image(), left, func(p color.RGBA) bool { return near8(p, k.up, 65) })
			ask := countPixels(tt.Image(), right, func(p color.RGBA) bool { return near8(p, k.down, 65) })
			if bid < 60 || ask < 60 {
				t.Errorf("single-level curves should span both halves, got bid=%d ask=%d colored pixels", bid, ask)
			}
			if !tt.HasText("买盘 99.93%") || !tt.HasText("卖盘 0.07%") {
				t.Error("small nonzero side should keep its displayed percentage")
			}
		})
	}
}
