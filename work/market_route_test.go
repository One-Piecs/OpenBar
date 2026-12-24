package main

import (
	"testing"

	"candle/market"
)

func TestMarketPreferredRouteMatrix(t *testing.T) {
	for _, symbol := range []string{"US:AAPL", "HKEX:00700", "SSE:600519", "SZSE:000001"} {
		for _, off := range []bool{false, true} {
			for _, raw := range []bool{false, true} {
				for _, eth := range []bool{false, true} {
					adjustment := market.AdjustmentForward
					if raw {
						adjustment = market.AdjustmentNone
					}
					a := &application{set: settings{HubOff: off, Adjustment: adjustment, StocksETH: eth}}
					quote := a.feedOf(symbol)
					bar := a.barFeed(symbol)
					q, qOK := quote.(market.Longbridge)
					b, bOK := bar.(market.Longbridge)
					if qOK != !off || bOK != !off {
						t.Fatalf("%s off=%v raw=%v eth=%v: quote=%T bar=%T", symbol, off, raw, eth, quote, bar)
					}
					if market.IsUSStock(symbol) {
						original := bar
						if bOK {
							original = b.Fallback
							want := "intraday"
							if eth {
								want = "all"
							}
							if b.Session != want {
								t.Fatalf("session=%q want=%q", b.Session, want)
							}
							if q.Session != "" {
								t.Fatal("quote route inherited chart session")
							}
						}
						y, ok := original.(market.Yahoo)
						if !ok || y.ETH != eth {
							t.Fatalf("Yahoo fallback=%+v", original)
						}
					} else {
						original := bar
						if bOK {
							original = b.Fallback
							want := "forward"
							if raw {
								want = "none"
							}
							if b.Adjust != want {
								t.Fatalf("adjust=%q want=%q", b.Adjust, want)
							}
						}
						e, ok := original.(market.Eastmoney)
						if !ok || e.Adjustment != adjustment {
							t.Fatalf("Eastmoney fallback=%+v", original)
						}
					}
				}
			}
		}
	}
	a := &application{}
	if _, ok := a.preferredMarketFeed("CME:ES", market.Yahoo{}, true).(market.Yahoo); !ok {
		t.Fatal("non-stock provider changed")
	}
}

func TestMarketBackwardAdjustmentUsesEastmoneyChart(t *testing.T) {
	a := &application{set: settings{Adjustment: market.AdjustmentBackward}}
	for _, symbol := range []string{"HKEX:00700", "SSE:600519"} {
		bar := a.barFeedOf(symbol)
		if east, ok := bar.(market.Eastmoney); !ok || east.Adjustment != market.AdjustmentBackward {
			t.Fatalf("%s backward-adjusted chart feed = %+v", symbol, bar)
		}
		quote := a.feedOf(symbol)
		if _, ok := quote.(market.Longbridge); !ok {
			t.Fatalf("%s quote feed = %T, want Longbridge", symbol, quote)
		}
	}
}
