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

func TestNativeDesktopStreamSessionPreservesETH(t *testing.T) {
	for _, iv := range []string{"1m", "2m", "3m", "5m", "10m", "15m", "20m", "30m", "45m", "1h", "2h", "3h", "4h"} {
		for _, extended := range []bool{false, true} {
			want := "regular"
			if extended {
				want = "all"
			}
			if got, ok := nativeDesktopStreamSession("US:AAPL", iv, extended); !ok || got != want {
				t.Fatal(iv, extended, got, ok)
			}
		}
	}
	for _, iv := range []string{"7m"} {
		if _, ok := nativeDesktopStreamSession("US:AAPL", iv, true); ok {
			t.Fatal("unsupported live period", iv)
		}
	}
	if got, ok := nativeDesktopStreamSession("HKEX:00700", "1m", true); !ok || got != "regular" {
		t.Fatal("HK must remain regular", got, ok)
	}
}

func TestNativeGroupedShortPageIsNotHistoryStart(t *testing.T) {
	if nativeDesktopAtStart(nativeDesktopChart{}, "12h", 3) {
		t.Fatal("budget-limited page marked as start")
	}
	if !nativeDesktopAtStart(nativeDesktopChart{}, "12h", 0) || !nativeDesktopAtStart(nativeDesktopChart{}, "1m", 3) {
		t.Fatal("empty grouped or short native page did not mark start")
	}
}

func TestNativeDailyUsesRegularQuoteStream(t *testing.T) {
	for _, extended := range []bool{false, true} {
		if got, ok := nativeDesktopStreamSession("US:AAPL", "1d", extended); !ok || got != "regular" {
			t.Fatal(extended, got, ok)
		}
	}
}

func TestNativeCalendarAndAsianRouting(t *testing.T) {
	for _, sym := range []string{"US:AAPL", "HKEX:00700", "SSE:600519", "SZSE:000001"} {
		for _, iv := range []string{"1d", "1w", "1M"} {
			if got, ok := nativeDesktopStreamSession(sym, iv, true); !ok || got != "regular" {
				t.Fatal(sym, iv, got, ok)
			}
		}
	}
}

func TestNativeDesktopIndexMappingDoesNotWidenResearch(t *testing.T) {
	for _, c := range []struct{ sym, want string }{
		{"SSE:000001", "000001.SH"},
		{"SSE:000300", "000300.SH"},
		{"SZSE:399001", "399001.SZ"},
		{"SZSE:399006", "399006.SZ"},
	} {
		got, err := nativeDesktopSymbol(c.sym)
		if err != nil || got != c.want {
			t.Fatal(c, got, err)
		}
		if _, err := v3ChartSymbol(c.sym); err == nil {
			t.Fatal("research index mapping unexpectedly widened", c)
		}
		if session, ok := nativeDesktopStreamSession(c.sym, "1m", true); !ok || session != "regular" {
			t.Fatal("index route", c, session, ok)
		}
	}
}
