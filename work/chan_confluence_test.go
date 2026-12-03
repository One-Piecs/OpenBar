package main

import (
	"testing"
	"time"

	"candle/market"
)

func TestChanEvidenceCryptoVolumeAndMACD(t *testing.T) {
	bars := make([]market.Bar, 40)
	for i := range bars {
		v := 100.
		if i == 39 {
			v = 200
		}
		bars[i] = market.Bar{T: int64(i+1) * 60000, O: 100, C: 100, H: 101, L: 99, V: v}
	}
	got := chanEvidence(bars, "BTCUSDT", "1m")
	if !got.MACDReady || got.MACDDirection != 0 || got.MACDMomentum != 0 || !got.VolumeReady || got.VolumeRatio != 2 || got.VolumeSamples != 20 {
		t.Fatalf("evidence %+v", got)
	}
	bars[30].V = 0
	if got := chanEvidence(bars, "BTCUSDT", "1m"); got.VolumeReady {
		t.Fatalf("zero history accepted %+v", got)
	}
}
func TestChanEvidenceStockUsesExchangeSlot(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	var bars []market.Bar
	for i := range 6 {
		at := time.Date(2026, 3, 2+i, 10, 0, 0, 0, loc)
		bars = append(bars, market.Bar{T: at.UnixMilli(), O: 10, H: 11, L: 9, C: 10, V: 100})
		if i < 5 {
			bars = append(bars, market.Bar{T: at.Add(time.Minute).UnixMilli(), O: 10, H: 11, L: 9, C: 10, V: 9999})
		}
	}
	bars[len(bars)-1].V = 200
	got := chanEvidence(bars, "US:AAPL", "1m")
	if !got.VolumeReady || got.VolumeSamples != 5 || got.VolumeRatio != 2 {
		t.Fatalf("same slot evidence %+v", got)
	}
}
func TestHigherChanInterval(t *testing.T) {
	if higherChanInterval("SSE:600519", "1h") != "1d" || higherChanInterval("BTCUSDT", "1h") != "4h" || higherChanInterval("US:AAPL", "1M") != "" {
		t.Fatal("higher interval mismatch")
	}
}
