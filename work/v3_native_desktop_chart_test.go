package main

import (
	"testing"

	"candle/market/v3feed"
)

func TestDesktopProviderBarsPreserveOHLCV(t *testing.T) {
	rows := []v3feed.Bar{{OpenAt: 60000, Open: "52.44", High: "53.51", Low: "52.40", Close: "53.01", Volume: 500}}
	bars, err := desktopProviderBars(rows)
	if err != nil || len(bars) != 1 || bars[0].C != 53.01 || bars[0].V != 500 {
		t.Fatal(bars, err)
	}
	rows[0].High = "52"
	if _, err := desktopProviderBars(rows); err == nil {
		t.Fatal("invalid provider candle admitted")
	}
}
